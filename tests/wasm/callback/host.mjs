// host.mjs: drives tests/wasm/callback/main.go (a reactor) under Node's
// WASI the way a browser page calls js.FuncOf functions, and checks gc's
// behaviour:
//   idle         a callback from an idle Go returns its result
//   idle sleep   one that waits for a timer holds the host, then returns
//   idle block   one that waits for nothing stops: deadlock
//   nested       a callback during a Go call into the host returns
//   nested sleep one that waits for a timer holds the host, then returns
//   nested block one that waits for nothing stops: deadlock, with a hint
//   nested deep  eight nested calls at once, the innermost one waiting
//                for a goroutine
//   frames       10,000 frames that each make a host handle leave the
//                handle table flat (finalizers run under the idle loop)
//
//   node tests/wasm/callback/host.mjs PROG.wasm
//
// Prints one line per check and exits 0 when every check passes. Each
// check runs in a child process of its own.
import { readFile } from "node:fs/promises";
import { wasiImports } from "../stdio.mjs";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

process.removeAllListeners("warning");
const { WASI } = await import("node:wasi");

const [prog, only] = process.argv.slice(2);
const mod = await WebAssembly.compile(await readFile(prog));
let fail = 0;
const check = (name, ok, detail) => {
  process.stdout.write((ok ? "ok   " : "FAIL ") + name + (detail ? ": " + detail : "") + "\n");
  if (!ok) fail = 1;
};

// A new instance with its own handle table; stderr collects what the
// program writes to fd 2.
async function start() {
  const p = { stderr: "", handles: new Map(), next: 1, most: 0 };
  const wasi = new WASI({ version: "preview1", args: ["prog"], env: {}, returnOnExit: true });
  const imports = wasiImports(wasi);
  const fdWrite = imports.wasi_snapshot_preview1.fd_write;
  imports.wasi_snapshot_preview1.fd_write = (fd, iovs, n, nw) => {
    if (fd === 2) {
      const dv = new DataView(p.ex.memory.buffer);
      for (let i = 0; i < n; i++) {
        const b = dv.getUint32(iovs + 8 * i, true), l = dv.getUint32(iovs + 8 * i + 4, true);
        p.stderr += new TextDecoder().decode(new Uint8Array(p.ex.memory.buffer, b, l));
      }
    }
    return fdWrite(fd, iovs, n, nw);
  };
  imports.host = {
    call: (k) => (k === 1 ? p.ex.inner(7) : k === 2 ? p.ex.blocker() : k === 3 ? p.ex.napper() : k >= 10 ? p.ex.nest(k - 10) : -1),
    drop: (h) => {
      if (!p.handles.delete(h)) throw new Error("drop of unknown handle " + h);
    },
    new_handle: (n) => {
      const h = p.next++;
      p.handles.set(h, new Uint8Array(n));
      p.most = Math.max(p.most, p.handles.size);
      return h;
    },
  };
  imports.marmot_host = { result_status: () => 1, result_read: () => -1, result_drop: () => {} };
  const inst = await WebAssembly.instantiate(mod, imports);
  p.ex = inst.exports;
  wasi.initialize(inst);
  return p;
}

// timed runs f and returns the milliseconds it took.
const timed = (f) => {
  const t = performance.now();
  f();
  return performance.now() - t;
};

// fatal runs export name on a new instance and checks that the program
// stops with each of msgs on stderr.
async function fatal(check_, name, msgs) {
  const f = await start();
  let threw = null;
  try {
    f.ex[name]();
  } catch (e) {
    threw = e;
  }
  const missing = msgs.filter((m) => !f.stderr.includes(m));
  check(check_, threw !== null && missing.length === 0,
    threw === null ? "returned" : missing.length ? "stderr: " + JSON.stringify(f.stderr.slice(0, 400)) : "");
}

const deadlock = "all goroutines are asleep - deadlock!";

// The checks. Each one runs in a child process of its own
// (host.mjs PROG.wasm CHECK): a runtime that fails one can stop its
// process, and the others still run and report.
const checks = {
  async idle() {
    const p = await start();
    p.ex.idle(14);
    check("idle", p.ex.result() === 42, "result " + p.ex.result());
  },
  async "idle sleep"() {
    const p = await start();
    const ms = timed(() => p.ex.idle_sleep());
    check("idle sleep", p.ex.result() === 7 && ms >= 19, "result " + p.ex.result() + ", " + ms.toFixed(1) + " ms");
  },
  async nested() {
    const p = await start();
    p.ex.outer(1);
    check("nested", p.ex.result() === 108, "result " + p.ex.result());
  },
  async "nested sleep"() {
    const p = await start();
    const ms = timed(() => p.ex.outer_sleep());
    check("nested sleep", p.ex.result() === 5 && ms >= 19, "result " + p.ex.result() + ", " + ms.toFixed(1) + " ms");
  },
  async "nested deep"() {
    const p = await start();
    p.ex.deep();
    check("nested deep", p.ex.result() === 115, "result " + p.ex.result());
  },
  async frames() {
    const p = await start();
    const N = 10000;
    for (let i = 0; i < N; i++) p.ex.frame();
    // A collection runs only when the heap grows: what is live at the end
    // is at most what one collection cycle leaves, far below N.
    check("frames", p.most < N / 4, "made " + (p.next - 1) + ", most live " + p.most + ", live at end " + p.handles.size);
  },
  "idle block": () => fatal("idle block", "idle_block", [deadlock]),
  "nested block": () => fatal("nested block", "stuck", [deadlock, "A js.FuncOf function must not"]),
};

if (only) {
  await checks[only]();
  process.exit(fail);
}

for (const name of Object.keys(checks)) {
  const r = spawnSync(process.execPath, [fileURLToPath(import.meta.url), prog, name], { encoding: "utf8" });
  const line = r.stdout.split("\n").find((l) => l === "ok   " + name || l.startsWith("ok   " + name + ":") || l.startsWith("FAIL " + name));
  if (line && line.startsWith("ok   ")) process.stdout.write(line + "\n");
  else check(name, false, line ? line.slice(("FAIL " + name).length).replace(/^: ?/, "") : "no result (exit " + r.status + "): " + JSON.stringify((r.stdout + r.stderr).slice(-300)));
}
process.exit(fail);
