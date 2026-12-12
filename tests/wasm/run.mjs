// run.mjs: runs a WASI preview 1 program (wasip1/wasm) under Node's WASI.
//
//   node tests/wasm/run.mjs [--dir HOST[:GUEST]]... PROG.wasm [ARGS...]
//
// The program gets ARGS (with its own name first, as argv[0]), the
// environment, stdin, stdout and stderr, and the directories given with
// --dir (none by default). Its proc_exit status becomes the exit status;
// a trap prints the error and exits with status 2, as a Go runtime fatal
// error does. MARMOT_WASM_HOST=browser runs it under the playground's
// browser WASI host instead (internal/play/static/run/wasi.js).
// MARMOT_WASM_MAXMEM=MIB caps the module's linear memory at MIB MiB (a
// maximum in its memory section), as a host with a memory limit does
// (Cloudflare Workers: 128 MB): a grow past it fails. Output to a full
// pipe waits for the reader (stdio.mjs).
import { readFile } from "node:fs/promises";
import { basename } from "node:path";
import { wasiImports, writeAll } from "./stdio.mjs";

// Node warns that WASI is experimental; the program's stderr must be its own.
process.removeAllListeners("warning");
const { WASI } = await import("node:wasi");

const argv = process.argv.slice(2);
const preopens = {};
while (argv.length && argv[0] === "--dir") {
  argv.shift();
  const spec = argv.shift() ?? "";
  const i = spec.indexOf(":");
  const host = i < 0 ? spec : spec.slice(0, i);
  const guest = i < 0 ? spec : spec.slice(i + 1);
  preopens[guest] = host;
}
if (argv.length === 0) {
  process.stderr.write("usage: node run.mjs [--dir HOST[:GUEST]]... PROG.wasm [ARGS...]\n");
  process.exit(2);
}
const [prog, ...args] = argv;

const wasi = new WASI({
  version: "preview1",
  args: [basename(prog), ...args],
  env: process.env,
  preopens,
  returnOnExit: true,
});

let code;
if (process.env.MARMOT_WASM_HOST === "browser") {
  // The browser's WASI host (the playground's internal/play/static/run/wasi.js) instead of
  // Node's: no files, stdin at EOF; what a program run on /play sees.
  const { runWasi } = await import(new URL("../../internal/play/static/run/wasi.js", import.meta.url));
  try {
    code = await runWasi(await readFile(prog), {
      args: [basename(prog), ...args],
      env: Object.fromEntries(Object.entries(process.env).filter(([k]) => k.startsWith("MARMOT_") || k.startsWith("GO"))),
      onStdout: (t) => writeAll(1, t),
      onStderr: (t) => writeAll(2, t),
    });
  } catch (e) {
    process.stderr.write(`wasm: ${e && e.stack ? e.stack : e}\n`);
    code = 2;
  }
  process.exit(code ?? 0);
}
// capMemory returns the module bytes with the maximum of its memory set to
// mib MiB.
function capMemory(b, mib) {
  const pages = mib * 16;
  const uleb = (o) => {
    let v = 0, s = 0, c;
    do {
      c = b[o++];
      v += (c & 0x7f) * 2 ** s;
      s += 7;
    } while (c & 0x80);
    return [v, o];
  };
  const enc = (v) => {
    const out = [];
    do {
      let c = v % 128;
      v = Math.floor(v / 128);
      if (v) c |= 0x80;
      out.push(c);
    } while (v);
    return out;
  };
  let o = 8;
  while (o < b.length) {
    const id = b[o];
    const [size, p] = uleb(o + 1);
    if (id === 5) {
      let [n, q] = uleb(p);
      if (n !== 1) throw new Error("MARMOT_WASM_MAXMEM: " + n + " memories");
      const flags = b[q++];
      let min;
      [min, q] = uleb(q);
      if (flags & 1) [, q] = uleb(q);
      if (min > pages) throw new Error("MARMOT_WASM_MAXMEM: the module starts with " + min + " pages, more than " + pages);
      const body = [1, (flags | 1), ...enc(min), ...enc(pages)];
      const rest = b.subarray(q, p + size);
      const sec = Uint8Array.from([...body, ...rest]);
      return Buffer.concat([b.subarray(0, o), Uint8Array.from([5, ...enc(sec.length)]), sec, b.subarray(p + size)]);
    }
    o = p + size;
  }
  throw new Error("MARMOT_WASM_MAXMEM: the module defines no memory");
}

try {
  let bytes = await readFile(prog);
  if (process.env.MARMOT_WASM_MAXMEM) bytes = capMemory(bytes, Number(process.env.MARMOT_WASM_MAXMEM));
  const module = await WebAssembly.compile(bytes);
  const instance = await WebAssembly.instantiate(module, wasiImports(wasi));
  code = wasi.start(instance);
} catch (e) {
  process.stderr.write(`wasm: ${e && e.stack ? e.stack : e}\n`);
  code = 2;
}
process.exitCode = code ?? 0;
