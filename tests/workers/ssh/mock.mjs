// mock.mjs DIST CLIENT N: run the Worker in DIST (app.wasm and worker.mjs of
// marmot build -target workers) in Node with a mock WebSocketPair, and
// connect CLIENT (client/main.go) to it. Each case loads a fresh copy of
// worker.mjs and sends the WebSocket upgrade as its first request, as a new
// Durable Object or a new isolate gets it. The client logs in and checks N
// keystroke echoes. A case fails when no byte moves for 20 s.
//
// With MOCK_CPU=1, each case also prints the CPU time of this process (the
// Worker side) for the login and per keystroke.
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { spawn } from "node:child_process";

const [dist, client, n] = process.argv.slice(2);
const cpu = () => {
  const u = process.cpuUsage();
  return (u.user + u.system) / 1000;
};
const wasm = await WebAssembly.compile(await readFile(join(dist, "app.wasm")));
globalThis.__appWasm = wasm;
const src = (await readFile(join(dist, "worker.mjs"), "utf8")).replace('import wasm from "./app.wasm";', "const wasm = globalThis.__appWasm;");

// The mock WebSocketPair: the server end sends to the client process.
let current = null;
class MockSocket extends EventTarget {
  constructor() {
    super();
    this.binaryType = "blob";
  }
  accept() {}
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
async function run(label, kex, fetch) {
  const c = { proc: null, server: null, marks: {}, timer: null };
  current = c;
  let fail = null;
  c.moved = () => {
    clearTimeout(c.timer);
    c.timer = setTimeout(() => {
      fail = "no byte moved for 20 s";
      c.proc.kill();
    }, 20000);
  };
  c.proc = spawn(client, [n, kex], { stdio: ["pipe", "pipe", "pipe"] });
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
  const res = await fetch(new Request("https://w.example/ssh", { headers: { Upgrade: "websocket" } }));
  if (!res.upgraded) fail = "no upgrade: status " + res.status;
  c.proc.stdout.on("data", (d) => {
    c.moved();
    const ab = d.buffer.slice(d.byteOffset, d.byteOffset + d.length);
    const ev = new Event("message");
    ev.data = c.server.binaryType === "arraybuffer" ? ab : new Blob([ab]);
    c.server.dispatchEvent(ev);
  });
  c.proc.stdout.on("end", () => c.server && c.server.dispatchEvent(new Event("close")));
  const code = await exited;
  clearTimeout(c.timer);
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
  const o = new m.MarmotObject({}, {});
  ok = (await run("object, mlkem768x25519, first request an upgrade", "mlkem768x25519-sha256", (r) => o.fetch(r))) && ok;
}
process.exit(ok ? 0 : 1);
