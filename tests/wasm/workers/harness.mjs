// harness.mjs: runs a -target workers build (DIR/app.wasm, DIR/worker.mjs)
// under Node with a mock env: KV in a Map (each operation settles after a
// timer, so concurrent requests interleave), variables, and a fetch that
// answers for one upstream URL. Prints one line per check.
//
//   node tests/wasm/workers/harness.mjs DIR hello|kv|d1|todo|runes|resp
//   HARNESS_URL=http://127.0.0.1:PORT node tests/wasm/workers/harness.mjs DIR EXAMPLE
import { readFile } from "node:fs/promises";
import { join } from "node:path";

const [dir, which] = process.argv.slice(2);
const wasm = await WebAssembly.compile(await readFile(join(dir, "app.wasm")));
let src = await readFile(join(dir, "worker.mjs"), "utf8");
src = src.replace('import wasm from "./app.wasm";', "const wasm = globalThis.__appWasm;").replace('import { env as workerEnv } from "cloudflare:workers";', "const workerEnv = globalThis.__workerEnv || {};");
globalThis.__appWasm = wasm;
// Wakes: the timeouts that the Worker sets and that fire, and the calls
// into Go. After the last request, an idle Worker has none (the idle line
// at the end); a timer or a call into Go there costs CPU in every isolate
// that has served a request.
const wakes = { set: 0, fired: 0, calls: 0 };
const realSetTimeout = globalThis.setTimeout;
globalThis.setTimeout = (f, ms, ...a) => {
  wakes.set++;
  return realSetTimeout(() => {
    wakes.fired++;
    f(...a);
  }, ms);
};
const RealInstance = WebAssembly.Instance;
WebAssembly.Instance = function (mod, imports) {
  const ex = {};
  for (const [k, v] of Object.entries(new RealInstance(mod, imports).exports)) {
    ex[k] = typeof v === "function" ? (...a) => (wakes.calls++, starting && startup.calls.push(k), v(...a)) : v;
  }
  return { exports: ex };
};
// Streams: the TransformStreams that the Worker makes, one for each
// response that it streams (the resp check).
let streams = 0;
globalThis.TransformStream = class extends TransformStream {
  constructor(...a) {
    super(...a);
    streams++;
  }
};
// Worker vars that go into the program's environment (worker.mjs reads
// them when it loads): the d1 check prints GOGC.
globalThis.__workerEnv = which === "d1" ? { GOGC: "400", OTHER: "not passed" } : undefined;
// Startup: the exports that the Worker calls while it loads, and what it
// logs and the timeouts it sets then (the resp check prints them).
const startup = { calls: [], logs: 0 };
let starting = true;
const [realLog, realError] = [console.log, console.error];
console.log = console.error = () => startup.logs++;
const worker = (await import("data:text/javascript;base64," + Buffer.from(src).toString("base64"))).default;
[console.log, console.error, starting] = [realLog, realError, false];
startup.set = wakes.set;

const line = (s) => process.stdout.write(s + "\n");
// What the program logs (fmt to stdout, workers' own messages) is part of
// the output.
console.log = (...a) => line("log: " + a.join(" "));
console.error = (...a) => line("err: " + a.join(" "));
const tick = () => new Promise((r) => realSetTimeout(r, 1));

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
// HARNESS_URL sends the same requests to a running Worker (wrangler dev)
// instead of the one in this process. Lines that count mock operations or
// show the program's log then differ.
const base = process.env.HARNESS_URL;
const req = base
  ? (path, init) => fetch(base + path, { redirect: "manual", ...init })
  : (path, init) => worker.fetch(new Request("https://w.example" + path, init), env, ctx);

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
  // Bodies past MARMOT_MAX_BODY (default 1 MiB), or with no Content-Length
  // (as here: Node's Request sends none), stream into Go.
  const big = new Uint8Array(2 << 20).fill(97);
  const sized = async (name, init) => {
    const r = await req("/echo", init);
    const b = new Uint8Array(await r.arrayBuffer());
    line(name + " " + r.status + " x-len " + r.headers.get("x-len") + " same " + (b.length === big.length && b.every((x) => x === 97)));
  };
  await sized("big post", { method: "POST", body: big });
  const stream = new ReadableStream({ start(c) { for (let i = 0; i < 4; i++) c.enqueue(big.subarray(i << 19, (i + 1) << 19)); c.close(); } });
  await sized("big stream", { method: "POST", body: stream, duplex: "half" });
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
} else if (which === "d1" || which === "todo") {
  // A D1 mock on node:sqlite. Like D1: arguments bind as given, raw()
  // returns the column names and then rows as arrays, integers come back as
  // JavaScript numbers (so beyond 2^53 they lose precision) and blobs as
  // arrays of numbers, and batch() is one transaction.
  const { DatabaseSync } = await import("node:sqlite");
  const sq = new DatabaseSync(":memory:");
  const out = (x) => (typeof x === "bigint" ? Number(x) : x instanceof Uint8Array ? [...x] : x);
  const bind = (a) => (a instanceof ArrayBuffer ? new Uint8Array(a) : a);
  const stmt = (sql, args = []) => ({
    sql,
    args,
    bind: (...a) => stmt(sql, a.map(bind)),
    async raw(o) {
      await tick();
      const s = sq.prepare(sql);
      s.setReturnArrays(true);
      s.setReadBigInts(true);
      const rows = s.all(...args).map((r) => r.map(out));
      return o && o.columnNames ? [s.columns().map((c) => c.name), ...rows] : rows;
    },
    async run() {
      await tick();
      const r = sq.prepare(sql).run(...args);
      return { success: true, meta: { changes: Number(r.changes), last_row_id: Number(r.lastInsertRowid) } };
    },
  });
  env.DB = {
    prepare: (sql) => stmt(sql),
    async batch(stmts) {
      await tick();
      sq.exec("BEGIN");
      try {
        const rs = [];
        for (const s of stmts) {
          const r = sq.prepare(s.sql).run(...s.args);
          rs.push({ success: true, meta: { changes: Number(r.changes), last_row_id: Number(r.lastInsertRowid) } });
        }
        sq.exec("COMMIT");
        return rs;
      } catch (e) {
        sq.exec("ROLLBACK");
        throw e;
      }
    },
  };
  if (which === "d1") {
    const r = await req("/check");
    line("check " + r.status);
    for (const l of (await r.text()).trimEnd().split("\n")) line(l);
  } else {
    const form = (path, f) => req(path, { method: "POST", body: new URLSearchParams(f) });
    const page = async () => {
      const r = await req("/");
      const t = await r.text();
      line("list " + r.status + " " + r.headers.get("content-type") + " items " + (t.match(/<li/g) || []).length + " done " + (t.match(/class=done/g) || []).length);
      line("timing " + /^d1;dur=[\d.]+, go;dur=[\d.]+$/.test(r.headers.get("server-timing")));
      return t;
    };
    await page();
    let r = await form("/add", { title: "<b>milk</b> & 'eggs'" });
    line("add " + r.status + " " + r.headers.get("location"));
    await form("/add", { title: "bread" });
    let t = await page();
    line("escaped " + t.includes("<span>&lt;b&gt;milk&lt;/b&gt; &amp; &#39;eggs&#39;</span>"));
    r = await form("/toggle", { id: "1" });
    line("toggle " + r.status);
    await page();
    line("add empty " + (await form("/add", { title: " " })).status);
    line("toggle no id " + (await form("/toggle", {})).status);
    line("debug off " + (await req("/debug/gc")).status);
  }
} else if (which === "runes") {
  await show("runes", "/");
} else if (which === "resp") {
  // Startup runs main and the warm export, and logs nothing.
  if (!base) line("startup: calls " + startup.calls.join(", ") + "; " + startup.logs + " log lines, " + startup.set + " timeouts set");
  // How each response goes out: whole, or as a stream (after a Flush, a
  // Transfer-Encoding of the handler's, or a wait inside the handler).
  const paths = ["/whole", "/writes", "/big", "/status", "/length", "/chunked", "/flush", "/flush-only", "/sleep", "/204", "/304", "/nothing"];
  const one = async (method, path) => {
    const s0 = streams;
    const r = await req(path, { method });
    const b = await r.text();
    const how = base ? "" : streams > s0 ? " stream" : " whole";
    const shown = b.length > 64 ? b.length + " bytes, all x " + /^x*$/.test(b) : JSON.stringify(b);
    line("resp " + method + " " + path + " " + r.status + how + " content-length " + r.headers.get("content-length") + " " + shown);
  };
  for (const p of paths) await one("GET", p);
  await one("HEAD", "/whole");
  await one("HEAD", "/flush");
  // The request as Go sees it. Header values are byte strings: "\xe9" is
  // é in Latin-1, which goes to Go as UTF-8. A 100 KB header needs a larger
  // record buffer; the request after it, the usual one.
  const many = {};
  for (let i = 0; i < 16; i++) many["x-h" + String(i).padStart(2, "0")] = "v" + i;
  const shown = async (name, path, init) => {
    const r = await req(path, init);
    for (const l of (await r.text()).trimEnd().split("\n")) line(name + " " + l);
  };
  await shown("req", "/req?q=%C3%A9&r=1", { headers: { "x-latin": "caf\xe9", "x-two": "a" } });
  await shown("req big", "/req", { headers: { "x-big": "y".repeat(100 << 10) } });
  await shown("req many", "/req", { headers: many });
  // Two requests at once whose bodies arrive late: each record must hold
  // only its own request.
  const late = (s) => new ReadableStream({ async start(c) { await new Promise((r) => realSetTimeout(r, 5)); c.enqueue(new TextEncoder().encode(s)); c.close(); } });
  const both = await Promise.all(["one", "two"].map((s) => req("/req?" + s, { method: "POST", body: late(s), duplex: "half", headers: { "x-who": s } }).then((r) => r.text())));
  for (const t of both) for (const l of t.trimEnd().split("\n")) line("req at once " + l);
} else {
  line("usage: harness.mjs DIR hello|kv|d1|todo|runes|resp");
  process.exit(2);
}
if (!base) {
  await Promise.all(waits);
  await new Promise((r) => realSetTimeout(r, 50));
  const w0 = { ...wakes };
  await new Promise((r) => realSetTimeout(r, 1500));
  line("idle 1.5 s after the last request: " + (wakes.set - w0.set) + " timeouts set, " + (wakes.fired - w0.fired) + " fired, " + (wakes.calls - w0.calls) + " calls into Go");
}
// Exit: a Worker that keeps a timer going would keep Node alive, and the
// idle line has already reported it.
process.exit(0);
