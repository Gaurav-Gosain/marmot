// mock.mjs DIST CLIENT N: run the Worker in DIST (app.wasm and worker.mjs of
// marmot build -target workers) in Node with a mock WebSocketPair, and
// connect CLIENT (client/main.go) to it. Each case loads a fresh copy of
// worker.mjs and sends the WebSocket upgrade as its first request, as a new
// Durable Object or a new isolate gets it. The object case delivers the
// WebSocket events to the object's methods (the hibernation API). The
// client logs in and checks N keystroke echoes. A case fails when no byte moves in 20 polls 1 s apart.
//
// The clock is workerd's (whole milliseconds, still while code runs), and
// each case also checks that the idle program does not make the host call
// Go in a loop (see tick in main.go).
//
// With MOCK_CPU=1, each case also prints the CPU time of this process (the
// Worker side) for the login and per keystroke.
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { spawn } from "node:child_process";

const [dist, client, n] = process.argv.slice(2);

// workerd's clock: whole milliseconds, still while code runs, and at a
// timeout the time it was set for (rounded down to whole milliseconds),
// or later. Timeouts are counted (calls).
const realNow = performance.now.bind(performance);
const realSetTimeout = setTimeout;
const realClearTimeout = clearTimeout;
const epoch = Date.now();
let clock = Math.floor(realNow());
let calls = 0;
const atEvent = () => (clock = Math.max(clock, Math.floor(realNow())));
Object.defineProperty(performance, "now", { value: () => clock, configurable: true });
Date.now = () => epoch + clock;
globalThis.setTimeout = (f, ms = 0, ...a) => {
  calls++;
  const due = clock + Math.floor(ms);
  return realSetTimeout(() => {
    clock = Math.max(clock, due);
    f(...a);
  }, ms);
};
globalThis.clearTimeout = realClearTimeout;
const sleep = (ms) => new Promise((r) => realSetTimeout(r, ms));
const cpu = () => {
  const u = process.cpuUsage();
  return (u.user + u.system) / 1000;
};
const wasm = await WebAssembly.compile(await readFile(join(dist, "app.wasm")));
globalThis.__appWasm = wasm;
const src = (await readFile(join(dist, "worker.mjs"), "utf8"))
  .replace('import wasm from "./app.wasm";', "const wasm = globalThis.__appWasm;")
  .replace('import { env as workerEnv } from "cloudflare:workers";', "const workerEnv = globalThis.__workerEnv || {};");

// The mock WebSocketPair: the server end sends to the client process.
let current = null;
class MockSocket extends EventTarget {
  constructor() {
    super();
    this.binaryType = "blob";
  }
  accept() {}
  serializeAttachment(a) {
    this.attachment = a;
  }
  deserializeAttachment() {
    return this.attachment;
  }
  send(d) {
    const b = typeof d === "string" ? Buffer.from(d) : ArrayBuffer.isView(d) ? Buffer.from(d.buffer, d.byteOffset, d.byteLength) : Buffer.from(d);
    current.moved();
    current.proc.stdin.write(b);
  }
  close() {
    current.proc.stdin.end();
  }
}
globalThis.WebSocketPair = class {
  constructor() {
    this[0] = {};
    this[1] = current.server = new MockSocket();
  }
};
// Node's Response refuses status 101; keep the upgrade as a flag.
const NodeResponse = Response;
globalThis.Response = class extends NodeResponse {
  constructor(body, init) {
    if (init && init.status === 101) {
      super(null, { status: 200 });
      this.upgraded = true;
      return;
    }
    super(body, init);
  }
};
const logs = [];
console.log = (...a) => logs.push(a.join(" "));

let copies = 0;
// obj, when set, is the Durable Object: messages and the close go to its
// webSocket* methods, as with the hibernation API.
async function run(label, kex, fetch, obj) {
  const c = { proc: null, server: null, marks: {}, timer: null, idle: 0 };
  current = c;
  let fail = null;
  // No progress: 20 polls a second apart with no byte moved. Polls, not one
  // 20 s timeout: after a frozen job thaws, a late timeout fires at once,
  // but the interval runs once.
  c.moved = () => (c.idle = 0);
  c.timer = setInterval(() => {
    if (++c.idle < 20) return;
    fail = "no byte moved in 20 polls 1 s apart";
    c.proc.kill();
  }, 1000);
  c.proc = spawn(client, [n, kex], { stdio: ["pipe", "pipe", "pipe"] });
  // A send after the client has closed its side fails with EPIPE. workerd
  // drops a send on a closed WebSocket, so the mock drops it too; the
  // case's checks judge the session.
  c.proc.stdin.on("error", (e) => {
    if (e.code !== "EPIPE") throw e;
  });
  let err = "";
  c.proc.stderr.on("data", (d) => {
    err += d;
    let i;
    while ((i = err.indexOf("\n")) >= 0) {
      const line = err.slice(0, i);
      err = err.slice(i + 1);
      if (line.startsWith("mark ")) c.marks[line.split(" ")[1]] = cpu();
      else fail = fail || "client: " + line;
    }
  });
  const exited = new Promise((r) => c.proc.on("exit", r));
  c.moved();
  atEvent();
  const res = await fetch(new Request("https://w.example/ssh", { headers: { Upgrade: "websocket" } }));
  if (!res.upgraded) fail = "no upgrade: status " + res.status;
  c.proc.stdout.on("data", (d) => {
    atEvent();
    c.moved();
    const ab = d.buffer.slice(d.byteOffset, d.byteOffset + d.length);
    if (obj) {
      obj.webSocketMessage(c.server, ab);
      return;
    }
    const ev = new Event("message");
    ev.data = c.server.binaryType === "arraybuffer" ? ab : new Blob([ab]);
    c.server.dispatchEvent(ev);
  });
  c.proc.stdout.on("end", () => {
    if (!c.server) return;
    if (obj) obj.webSocketClose(c.server, 1000, "", true);
    else c.server.dispatchEvent(new Event("close"));
  });
  const code = await exited;
  clearInterval(c.timer);
  // Idle: the program's 16.7 ms ticker (main.go) alone sets about 60
  // timeouts a second, in each copy of the Worker loaded so far (they all
  // go on running). A host that calls Go before a timer is due sets far
  // more.
  if (!fail) {
    const c0 = calls;
    await sleep(1000);
    const k = calls - c0;
    if (k > 90 * copies)
      fail = k + " timeouts in 1 s of idle (at most " + 90 * copies + " for " + copies + " programs with a 16.7 ms ticker): the host calls Go before its timer is due";
  }
  if (!fail && code !== 0) fail = "client exit " + code;
  if (fail) {
    console.error("FAIL ssh mock " + label + ": " + fail);
    for (const l of logs.slice(-10)) console.error("  " + l);
    return false;
  }
  let extra = "";
  if (process.env.MOCK_CPU === "1") {
    const m = c.marks;
    extra = ` (Worker CPU: login ${(m["login-end"] - m["login-start"]).toFixed(2)} ms, ${(((m["keys-end"] - m["keys-start"]) / n) * 1000).toFixed(1)} us per keystroke)`;
  }
  console.error("ok   ssh mock " + label + extra);
  return true;
}

// fresh loads a new copy of worker.mjs: a new isolate.
async function fresh() {
  return import("data:text/javascript;base64," + Buffer.from(src + "\n// copy " + copies++ + "\n").toString("base64"));
}

let ok = true;
{
  const m = await fresh();
  ok = (await run("plain, curve25519, first request an upgrade", "curve25519-sha256", (r) => m.default.fetch(r, {}, { waitUntil() {} }))) && ok;
}
{
  const m = await fresh();
  // The object's state: the hibernation API and an alarm.
  let o, alarm = null;
  const state = {
    acceptWebSocket() {},
    storage: {
      setAlarm(at) {
        calls++;
        realClearTimeout(alarm);
        alarm = realSetTimeout(() => {
          clock = Math.max(clock, at - epoch);
          o.alarm();
        }, Math.max(0, at - Date.now()));
      },
    },
  };
  o = new m.MarmotObject(state, {});
  ok = (await run("object, mlkem768x25519, first request an upgrade", "mlkem768x25519-sha256", (r) => o.fetch(r), o)) && ok;
  realClearTimeout(alarm);
}
// The default goroutine stack: /deep?n=32 needs more than 64 KiB (the
// runtime's own default) in dev and in -release. Real programs (x/crypto/ssh
// with Bubble Tea) need more than 64 KiB, and worker.mjs sets 256K.
{
  const label = "the default stack holds 32 levels of /deep";
  const m = await fresh();
  const errs = [];
  const realError = console.error;
  console.error = (...a) => errs.push(a.join(" "));
  const r = await Promise.race([
    m.default.fetch(new Request("https://w.example/deep?n=32"), {}, { waitUntil() {} }).then((r) => r, (e) => e),
    sleep(5000).then(() => "no answer in 5 s"),
  ]);
  console.error = realError;
  const text = r instanceof Response ? await r.text() : String(r);
  if (r instanceof Response && r.status === 200 && text.startsWith("deep 32 ")) console.error("ok   ssh mock " + label);
  else {
    console.error("FAIL ssh mock " + label + ": " + (r instanceof Response ? r.status + " " + JSON.stringify(text) : text));
    for (const l of errs.slice(-6)) console.error("  " + l);
    ok = false;
  }
}
// A program that stops. A Worker var reaches the Go runtime: with
// MARMOT_STACKSIZE=32K, /deep?n=32 overflows its goroutine stack, and the
// stack check stops the program. The isolate must then answer a later
// request at once with a 500, not run it on what is left of the runtime.
{
  const label = "32K stack from a Worker var: the program stops, a later request gets a 500";
  globalThis.__workerEnv = { MARMOT_STACKSIZE: "32K" };
  const m = await fresh();
  globalThis.__workerEnv = undefined;
  const onThrow = () => {};
  process.on("uncaughtException", onThrow);
  const errs = [];
  const realError = console.error;
  console.error = (...a) => errs.push(a.join(" "));
  const ask = (path) => Promise.race([
    m.default.fetch(new Request("https://w.example" + path), {}, { waitUntil() {} }).then((r) => r, (e) => e),
    sleep(5000).then(() => "no answer in 5 s"),
  ]);
  const first = await ask("/deep?n=32");
  const later = await ask("/");
  const show = async (r) => (r instanceof Response ? r.status + " " + JSON.stringify(await r.text()) : String(r));
  const firstText = await show(first), laterText = await show(later);
  console.error = realError;
  process.off("uncaughtException", onThrow);
  const why = [];
  if (first instanceof Response && first.status === 200) why.push("the deep request went through: the stack var did not reach the runtime");
  if (typeof first === "string" && first.startsWith("no answer")) why.push("the deep request got no answer");
  if (!errs.some((l) => l.includes("stack overflow"))) why.push("no stack overflow in the log");
  if (!(later instanceof Response) || later.status !== 500 || !laterText.includes("the Go program stopped")) why.push("the later request: " + laterText);
  if (why.length) {
    console.error("FAIL ssh mock " + label + ": " + why.join("; ") + " (deep: " + firstText + ")");
    for (const l of errs.slice(-10)) console.error("  " + l);
    ok = false;
  } else console.error("ok   ssh mock " + label);
}
process.exit(ok ? 0 : 1);
