// fdstat.test.mjs: what the -target web and -target workers hosts report
// for fds 0 to 2. The runtime takes a character device for a terminal and
// then colours its panic report, so a host reports one only when the output
// goes to a terminal: app.mjs with run's terminal option, worker.mjs never.
// A hand-encoded module stands in for the program: its _initialize reads
// the type of fd 2 with fd_fdstat_get and exits with it as the exit code.
//
//   node --test tests/wasm/web/fdstat.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { fileURLToPath, pathToFileURL } from "node:url";
import { dirname, join } from "node:path";

const root = join(dirname(fileURLToPath(import.meta.url)), "../../..");
const leb = (n) => {
  const b = [];
  do {
    let x = n & 0x7f;
    n >>>= 7;
    if (n) x |= 0x80;
    b.push(x);
  } while (n);
  return b;
};
const str = (s) => [...leb(s.length), ...new TextEncoder().encode(s)];
const vec = (items) => [...leb(items.length), ...items.flat()];
const section = (id, body) => [id, ...leb(body.length), ...body];
const body = (code) => [...leb(code.length + 1), 0, ...code]; // no locals
const W = "wasi_snapshot_preview1";
const bytes = new Uint8Array([
  0x00, 0x61, 0x73, 0x6d, 1, 0, 0, 0,
  // types: () -> (), (i32 i32) -> i32, (i32) -> (), () -> i64
  ...section(1, vec([[0x60, 0, 0], [0x60, 2, 0x7f, 0x7f, 1, 0x7f], [0x60, 1, 0x7f, 0], [0x60, 0, 1, 0x7e]])),
  ...section(2, vec([[...str(W), ...str("fd_fdstat_get"), 0, 1], [...str(W), ...str("proc_exit"), 0, 2]])),
  ...section(3, vec([[0], [3]])),
  ...section(5, vec([[0x00, 1]])),
  ...section(7, vec([[...str("memory"), 2, 0], [...str("_initialize"), 0, 2], [...str("marmot_web_start"), 0, 3]])),
  ...section(10, vec([
    // _initialize: fd_fdstat_get(2, 16); proc_exit(load8_u(16))
    body([0x41, 2, 0x41, 16, 0x10, 0, 0x1a, 0x41, 16, 0x2d, 0, 0, 0x10, 1, 0x0b]),
    // marmot_web_start: -1
    body([0x42, 0x7f, 0x0b]),
  ])),
]);
const url = "data:application/wasm;base64," + Buffer.from(bytes).toString("base64");

async function webFiletype(options) {
  // A new module instance per run: app.mjs runs one program.
  const app = await import(pathToFileURL(join(root, "internal/driver/web/app.mjs")).href + "?" + Math.random());
  await app.run({ url, ...options });
  return app.exit;
}

test("-target web: the console is not a terminal", async () => {
  assert.notEqual(await webFiletype({}), 2);
  assert.notEqual(await webFiletype({ output: () => {} }), 2);
});

test("-target web: run's terminal option gives a terminal", async () => {
  assert.equal(await webFiletype({ terminal: true }), 2);
});

test("-target workers: the log is not a terminal", async () => {
  let src = await readFile(join(root, "internal/driver/workers/worker.mjs"), "utf8");
  assert.ok(src.includes('import wasm from "./app.wasm";'));
  src = src.replace('import wasm from "./app.wasm";', "const wasm = globalThis.__fdstatWasm;").replace('import { env as workerEnv } from "cloudflare:workers";', "const workerEnv = globalThis.__workerEnv || {};");
  // A data: URL module resolves no relative import: the output module by its file URL.
  src = src.replace('"../glue/output.mjs"', JSON.stringify(pathToFileURL(join(root, "internal/driver/glue/output.mjs")).href));
  globalThis.__fdstatWasm = new WebAssembly.Module(bytes);
  // _initialize runs at import, and its proc_exit throws the exit.
  const err = await import("data:text/javascript;base64," + Buffer.from(src).toString("base64")).then(() => null, (e) => e);
  assert.ok(err && "code" in err, "the module's exit did not reach the import: " + err);
  assert.notEqual(err.code, 2);
});
