// harness.mjs: runs a -target workers build (DIR/app.wasm, DIR/worker.mjs)
// under Node with a mock env: KV in a Map (each operation settles after a
// timer, so concurrent requests interleave), variables, and a fetch that
// answers for one upstream URL. Prints one line per check.
//
//   node tests/wasm/workers/harness.mjs DIR hello|kv
import { readFile } from "node:fs/promises";
import { join } from "node:path";

const [dir, which] = process.argv.slice(2);
const wasm = await WebAssembly.compile(await readFile(join(dir, "app.wasm")));
let src = await readFile(join(dir, "worker.mjs"), "utf8");
src = src.replace('import wasm from "./app.wasm";', "const wasm = globalThis.__appWasm;").replace('import { env as workerEnv } from "cloudflare:workers";', "const workerEnv = globalThis.__workerEnv || {};");
globalThis.__appWasm = wasm;
const worker = (await import("data:text/javascript;base64," + Buffer.from(src).toString("base64"))).default;

const line = (s) => process.stdout.write(s + "\n");
// What the program logs (fmt to stdout, workers' own messages) is part of
// the output.
console.log = (...a) => line("log: " + a.join(" "));
console.error = (...a) => line("err: " + a.join(" "));
const tick = () => new Promise((r) => setTimeout(r, 1));

const store = new Map();
const kvOps = { n: 0 };
const COUNTS = {
  async get(k, type) {
    kvOps.n++;
    await tick();
    const v = store.get(k);
    return v === undefined ? null : type === "arrayBuffer" ? new TextEncoder().encode(v).buffer : v;
  },
  async put(k, v) {
    kvOps.n++;
    await tick();
    store.set(k, typeof v === "string" ? v : new TextDecoder().decode(v));
  },
  async delete(k) {
    await tick();
    store.delete(k);
  },
};
const env = { COUNTS, STAGE: "test", UPSTREAM: "https://upstream.example/data" };
const realFetch = globalThis.fetch;
globalThis.fetch = async (url, init) => {
  if (String(url) !== env.UPSTREAM) return realFetch(url, init);
  await tick();
  return new Response(JSON.stringify({ ok: true, pad: "x".repeat(1000) }), { headers: { "content-type": "application/json" } });
};
const waits = [];
const ctx = { waitUntil: (p) => waits.push(p), passThroughOnException() {} };
const req = (path, init) => worker.fetch(new Request("https://w.example" + path, init), env, ctx);

async function show(name, path, init) {
  const r = await req(path, init);
  line(name + " " + r.status + " " + JSON.stringify(await r.text()));
  return r;
}

if (which === "hello") {
  await show("hello", "/x?y=1");
  await show("hello post", "/p", { method: "POST", body: "abc" });
} else if (which === "kv") {
  await show("hits", "/hits");
  await show("hits", "/hits");
  const r = await show("echo", "/echo", { method: "POST", body: "ping-pong" });
  line("echo x-len " + r.headers.get("x-len"));
  await show("fetch", "/fetch");
  await show("sleep", "/sleep?ms=30");
  await show("panic", "/panic");
  // Bodies past MARMOT_MAX_BODY (default 1 MiB) get a 413, with or without
  // a Content-Length, and the isolate goes on serving.
  const big = new Uint8Array(2 << 20).fill(97);
  await show("big post", "/echo", { method: "POST", body: big });
  const stream = new ReadableStream({ start(c) { for (let i = 0; i < 4; i++) c.enqueue(big.subarray(i << 19, (i + 1) << 19)); c.close(); } });
  await show("big stream", "/echo", { method: "POST", body: stream, duplex: "half" });
  const r1 = await req("/echo", { method: "POST", body: big.subarray(0, 1 << 20) });
  line("1 MiB post " + r1.status + " x-len " + r1.headers.get("x-len"));
  await r1.arrayBuffer();
  await show("after big", "/hits");
  // 50 requests at once: each waits on KV twice, so they interleave.
  store.set("hits", "0");
  const before = kvOps.n;
  const rs = await Promise.all(Array.from({ length: 50 }, () => req("/hits")));
  const bodies = await Promise.all(rs.map((r) => r.json()));
  const ok = rs.every((r) => r.status === 200);
  const distinct = new Set(bodies.map((b) => b.hits)).size;
  line("concurrent: 50 answered " + ok + ", kv ops " + (kvOps.n - before) + ", interleaved " + (distinct < 50));
  await Promise.all(waits);
  line("waitUntil promises settled " + waits.length);
} else {
  line("usage: harness.mjs DIR hello|kv");
  process.exit(2);
}
