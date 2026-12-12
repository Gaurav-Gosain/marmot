// host.mjs: drives the //go:wasmexport test programs under Node's WASI.
//
//   node tests/wasm/export/host.mjs reactor PROG.wasm
//   node tests/wasm/export/host.mjs exe PROG.wasm
//
// reactor: a -buildmode=c-shared module (reactor/main.go): calls an export
// before _initialize (a trap, with gc's message), then _initialize, then
// every export, printing each result. exe: a module with _start
// (exe/main.go) whose main calls the import host.callback, which calls the
// export twice. The output of a marmot build and of a gc build must match.
import { readFile } from "node:fs/promises";
import { wasiImports } from "../stdio.mjs";

process.removeAllListeners("warning");
const { WASI } = await import("node:wasi");

const [mode, prog] = process.argv.slice(2);
const bytes = await readFile(prog);
const mod = await WebAssembly.compile(bytes);

function newWasi() {
  return new WASI({ version: "preview1", args: ["prog"], env: {}, returnOnExit: true });
}

async function instantiate(wasi, callback) {
  const imports = wasiImports(wasi);
  imports.host = { callback: (x) => callback(x) };
  return WebAssembly.instantiate(mod, imports);
}

const line = (s) => process.stdout.write(s + "\n");

function trap(name, f) {
  try {
    f();
    line(name + ": no trap");
  } catch (e) {
    line(name + ": trap " + (e instanceof WebAssembly.RuntimeError ? "RuntimeError" : e.constructor.name + " " + e.message));
  }
}

if (mode === "reactor") {
  const names = WebAssembly.Module.exports(mod).map((e) => e.name).filter((n) => !n.startsWith("asyncify")).sort();
  line("exports: " + names.join(" "));
  {
    // An export before _initialize.
    const wasi = newWasi();
    const inst = await instantiate(wasi, () => 0);
    trap("add before _initialize", () => inst.exports.add(1, 2));
  }
  const wasi = newWasi();
  let ex;
  const inst = await instantiate(wasi, (x) => {
    line("callback " + x);
    return ex.inner(x);
  });
  ex = inst.exports;
  wasi.initialize(inst);
  line("add " + ex.add(2, 3));
  line("add wraps " + ex.add(0x7fffffff, 1));
  line("add64 " + ex.add64(-1n, 5n));
  line("fmul " + ex.fmul(1.5, 2.25));
  line("inc " + ex.inc() + " " + ex.inc() + " " + ex.inc());
  line("not " + ex.not(0) + " " + ex.not(1));
  const mem = () => new Uint8Array(ex.memory.buffer);
  const sp = ex.scratch();
  const s = new TextEncoder().encode("ab");
  mem().set(s, sp);
  line("greet " + ex.greet(sp, s.length, 3));
  const p = sp + 32;
  new DataView(ex.memory.buffer).setInt32(p, 40, true);
  const r = ex.bump(p, 2);
  line("bump same " + (r === p) + " value " + new DataView(ex.memory.buffer).getInt32(p, true));
  line("roundtrip " + ex.roundtrip(7));
  line("sleep " + ex.sleep(20));
  line("spawn " + ex.spawn(10));
  line("churn " + ex.churn(200));
  line("outer " + ex.outer(5));
  line("roundtrip again " + ex.roundtrip(8));
  line("iface " + ex.iface(3));
  ex.panics();
  line("done");
} else if (mode === "exe") {
  {
    const wasi = newWasi();
    const inst = await instantiate(wasi, () => 0);
    trap("twice before _start", () => inst.exports.twice(1));
  }
  const wasi = newWasi();
  let ex;
  const inst = await instantiate(wasi, (x) => {
    line("callback " + x);
    return ex.twice(x) + 1;
  });
  ex = inst.exports;
  const code = wasi.start(inst);
  line("exit " + code);
} else {
  process.stderr.write("usage: node host.mjs reactor|exe PROG.wasm\n");
  process.exit(2);
}
