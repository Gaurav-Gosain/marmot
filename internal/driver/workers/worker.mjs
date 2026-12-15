// worker.mjs: the JavaScript side of a Go program built with
// marmot build -target workers. Written by marmot next to app.wasm.
//
// The module is instantiated once per isolate. _initialize runs the Go
// program's main, which registers its handlers (workers.Serve). Each
// request goes to Go with marmot_workers_request; Go answers through the
// resp_* imports. Calls that wait for a promise (KV, fetch) return a handle;
// when the promise settles, the result is kept under the handle and Go is
// called with marmot_host_complete. Every export returns when no
// goroutine can run, with the time to Go's next timer in nanoseconds (-1:
// none), and a timeout calls marmot_host_tick then.
//
// In the Durable Object, WebSockets use the hibernation API and Go's timers
// of ALARM_MS or more use the object's alarm. Then each WebSocket message
// and each alarm is its own event with its own CPU limit. With a timeout,
// all the work after the upgrade counts against the upgrade request, and
// a session ends when that request runs out of CPU time.
import wasm from "./app.wasm";
import { env as workerEnv } from "cloudflare:workers";

const enc = new TextEncoder();
const dec = new TextDecoder();

let ex = null; // the instance's exports
let env = {}; // the bindings of the latest request
const requests = new Map(); // id -> request state
const results = new Map(); // handle -> { status, bytes }
const contexts = new Map(); // request id -> { ctx, pending promises, ended }, while it lives
let nextId = 1;
let nextHandle = 1;
let timer = null;
let timerAt = Infinity;
let objectState = null; // the Durable Object's state, in its isolate
// current is the request whose event runs now (its id), or 0 outside a
// request: startup, a timer of no request, a WebSocket event, an alarm.
let current = 0;
let timerOwner = 0; // the context that made Go's timeout
let alarmAt = Infinity; // when the object's alarm fires
const ALARM_MS = 50;
// LINGER_MS: how long after its response a request's context stays alive
// for a Go timeout that it set. workerd runs waitUntil work for 30 s after
// the response at most.
const LINGER_MS = 25000;
// KEEP_MS: while a WebSocket is open, an alarm comes at least this often.
// An object with no event for some seconds can hibernate, and then the Go
// program and its sessions are gone.
const KEEP_MS = 5000;

const u8 = () => new Uint8Array(ex.memory.buffer);
const view = () => new DataView(ex.memory.buffer);
const str = (p, n) => dec.decode(u8().subarray(p, p + n));
const bytes = (p, n) => u8().slice(p, p + n);

// copyOut copies b to Go's buffer (p, n) and returns b's length: Go calls
// again with a larger buffer when it did not fit.
function copyOut(b, p, n) {
  if (b.length <= n) u8().set(b, p);
  return b.length;
}

// ---- WASI preview 1, as far as Go needs it in a Worker ----

class Exit extends Error {
  constructor(code) {
    super("exit " + code);
    this.code = code;
  }
}

const ESUCCESS = 0, EBADF = 8, ENOSYS = 52;

// environ is the program's environment, NUL-terminated entries: the
// defaults below, then each Worker var (a string binding) whose name starts
// with MARMOT_ or is GOGC or GOMEMLIMIT, which wins over a default. The Go runtime reads it at
// startup, in the global scope, where only the importable env has the
// bindings. MARMOT_STACKSIZE: the runtime's default of 64 KiB overflowed in
// the SSH handshake of real programs (x/crypto/ssh with Bubble Tea: the
// deepest stack is between 64 and 96 KiB), and the stack check stops the
// program then.
const vars = new Map([["MARMOT_STACKSIZE", "256K"]]);
for (const [k, v] of Object.entries(workerEnv || {})) if ((k.startsWith("MARMOT_") || k === "GOGC" || k === "GOMEMLIMIT") && typeof v === "string") vars.set(k, v);
const environ = [...vars].map(([k, v]) => enc.encode(k + "=" + v + "\0"));

// size parses a byte count with an optional k, M or G suffix (powers of
// 1024), or returns def when s is missing or not a size.
function size(s, def) {
  const m = /^\s*(\d+)\s*([kKmMgG]?)\s*$/.exec(s || "");
  if (!m) return def;
  return Number(m[1]) * { "": 1, k: 1024, m: 1048576, g: 1073741824 }[m[2].toLowerCase()];
}

// maxBody is the largest request body read whole before Go runs:
// MARMOT_MAX_BODY, default 1 MiB. Cloudflare passes bodies up to 100 MB and
// an isolate has 128 MB, so a larger body, or one of unknown length,
// streams into Go one chunk at a time.
const maxBody = size(vars.get("MARMOT_MAX_BODY"), 1 << 20);

// readBody returns request's body when its Content-Length is at most
// maxBody, or null: then Go reads the body as a stream (req_read).
async function readBody(request) {
  if (!request.body) return new Uint8Array();
  const len = request.headers.get("Content-Length");
  if (len === null || !(Number(len) <= maxBody)) return null;
  return new Uint8Array(await request.arrayBuffer());
}

// pump starts the reads that Go asked for on r's body (req_read). It runs
// in r's context only: workerd refuses I/O on a request's body from
// another request. Each read keeps the context alive until it settles,
// and its answer goes to Go as the result of the read's handle: a chunk,
// no value at the end of the body, or an error.
function pump(r) {
  const c = contexts.get(r.id);
  while (r.reads.length > 0) {
    const h = r.reads.shift();
    if (c) c.pending++;
    const p = r.reader
      .read()
      .then(
        (x) => results.set(h, x.done ? { status: 1, bytes: new Uint8Array() } : { status: 0, bytes: x.value }),
        (e) => results.set(h, { status: 2, bytes: enc.encode(String(e && e.message ? e.message : e)) }),
      )
      .then(() => {
        if (c) c.pending--;
        if (!stopped) run(r.id, () => ex.marmot_host_complete(h));
      })
      .finally(() => {
        if (c && c.pending === 0 && c.ended && !c.hold) contexts.delete(r.id);
        const rr = requests.get(r.id);
        if (rr) arm(rr);
      });
    if (c) c.ctx.waitUntil(p.catch(() => {}));
  }
}
import { outputLines } from "../glue/output.mjs"; // marmot:output
// console.log takes whole lines.
const output = outputLines((fd, line) => (fd === 1 ? console.log : console.error)(line));
const nowNs = () => BigInt(Math.round(performance.now() * 1e6));
const wasi = {
  args_sizes_get(pn, pb) {
    view().setUint32(pn, 1, true);
    view().setUint32(pb, 4, true);
    return ESUCCESS;
  },
  args_get(p, b) {
    view().setUint32(p, b, true);
    u8().set(enc.encode("app\0"), b);
    return ESUCCESS;
  },
  environ_sizes_get(pn, pb) {
    view().setUint32(pn, environ.length, true);
    view().setUint32(pb, environ.reduce((n, e) => n + e.length, 0), true);
    return ESUCCESS;
  },
  environ_get(p, b) {
    for (const e of environ) {
      view().setUint32(p, b, true);
      u8().set(e, b);
      p += 4;
      b += e.length;
    }
    return ESUCCESS;
  },
  clock_res_get(id, p) {
    view().setBigUint64(p, 1000n, true);
    return ESUCCESS;
  },
  clock_time_get(id, prec, p) {
    view().setBigUint64(p, id === 0 ? BigInt(Date.now()) * 1000000n : nowNs(), true);
    return ESUCCESS;
  },
  fd_write(fd, iovs, n, pw) {
    if (fd !== 1 && fd !== 2) return EBADF;
    const v = view();
    let total = 0;
    for (let i = 0; i < n; i++) {
      const p = v.getUint32(iovs + 8 * i, true), len = v.getUint32(iovs + 8 * i + 4, true);
      output(fd, u8().subarray(p, p + len));
      total += len;
    }
    v.setUint32(pw, total, true);
    return ESUCCESS;
  },
  fd_read: () => EBADF,
  fd_close: () => ESUCCESS,
  fd_seek: () => ESUCCESS,
  fd_sync: () => ESUCCESS,
  // fds 0 to 2 are of unknown type (0): output goes to the log, not to a
  // terminal, and the runtime takes a character device (2) for a terminal.
  fd_fdstat_get(fd, p) {
    if (fd > 2) return EBADF;
    const v = view();
    v.setUint8(p, 0);
    v.setUint16(p + 2, 0, true);
    v.setBigUint64(p + 8, 0xffffffffffffffffn, true);
    v.setBigUint64(p + 16, 0xffffffffffffffffn, true);
    return ESUCCESS;
  },
  fd_fdstat_set_flags: () => ESUCCESS,
  fd_prestat_get: () => EBADF,
  fd_prestat_dir_name: () => EBADF,
  random_get(p, n) {
    const b = u8().subarray(p, p + n);
    if (atStartup) {
      // workerd allows no random values in the global scope, where the Go
      // runtime starts (its hash seeds): Math.random there, and the seeds
      // are not secret until the first request.
      for (let i = 0; i < n; i++) b[i] = (Math.random() * 256) | 0;
    } else {
      for (let i = 0; i < n; i += 65536) crypto.getRandomValues(b.subarray(i, Math.min(n, i + 65536)));
    }
    return ESUCCESS;
  },
  sched_yield: () => ESUCCESS,
  proc_exit(code) {
    throw new Exit(code);
  },
  // A sleep without the idle loop (a program that blocks in a handler
  // without workers): report every subscription ready at once.
  poll_oneoff(inp, outp, nsubs, pn) {
    const v = view();
    for (let i = 0; i < nsubs; i++) {
      const s = inp + 48 * i, e = outp + 32 * i;
      v.setBigUint64(e, v.getBigUint64(s, true), true);
      v.setUint16(e + 8, 0, true);
      v.setUint8(e + 10, v.getUint8(s + 8));
    }
    v.setUint32(pn, nsubs, true);
    return ESUCCESS;
  },
};

// ---- the records Go and this file exchange (workers/workers.go) ----
//
// A record holds little-endian uint32s and strings, each string a uint32
// length and then its UTF-8 bytes. A header list is a uint32 count and then
// a name and a value for each header. The put functions append to one
// buffer that the module reuses, and recEnd copies the record out. Code
// between the first put and recEnd must not wait: another request would
// write into the same buffer.
let recBuf = new Uint8Array(4096);
let recView = new DataView(recBuf.buffer);
let recLen = 0;

// recRoom makes room for n more bytes.
function recRoom(n) {
  if (recLen + n <= recBuf.length) return;
  let size = recBuf.length * 2;
  while (size < recLen + n) size *= 2;
  const b = new Uint8Array(size);
  b.set(recBuf.subarray(0, recLen));
  recBuf = b;
  recView = new DataView(b.buffer);
}

function putU32(n) {
  recRoom(4);
  recView.setUint32(recLen, n, true);
  recLen += 4;
}

function putString(s) {
  // UTF-8 takes at most 3 bytes for one UTF-16 code unit.
  recRoom(4 + 3 * s.length);
  const n = enc.encodeInto(s, recBuf.subarray(recLen + 4)).written;
  recView.setUint32(recLen, n, true);
  recLen += 4 + n;
}

// putLatin1 puts s, a byte string (no code unit above 0xff, as in a
// method, a URL or a header), as UTF-8 with a JavaScript loop: encodeInto
// is a call out of JavaScript for each string. Another string goes to
// putString.
function putLatin1(s) {
  const n = s.length;
  recRoom(4 + 2 * n);
  const b = recBuf;
  let o = recLen + 4;
  for (let i = 0; i < n; i++) {
    const c = s.charCodeAt(i);
    if (c < 0x80) b[o++] = c;
    else if (c < 0x100) {
      b[o++] = 0xc0 | (c >> 6);
      b[o++] = 0x80 | (c & 0x3f);
    } else return putString(s);
  }
  recView.setUint32(recLen, o - recLen - 4, true);
  recLen = o;
}

function putHeaders(headers) {
  const at = recLen;
  putU32(0);
  let n = 0;
  headers.forEach((v, k) => {
    putLatin1(k);
    putLatin1(v);
    n++;
  });
  recView.setUint32(at, n, true);
}

// recEnd returns a copy of the record, with the bytes of tail after it.
function recEnd(tail) {
  const out = new Uint8Array(recLen + (tail ? tail.length : 0));
  out.set(recBuf.subarray(0, recLen));
  if (tail) out.set(tail, recLen);
  recLen = 0;
  // A record of large headers does not keep its buffer.
  if (recBuf.length > 65536) {
    recBuf = new Uint8Array(4096);
    recView = new DataView(recBuf.buffer);
  }
  return out;
}

function concat(parts) {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let o = 0;
  for (const p of parts) {
    out.set(p, o);
    o += p.length;
  }
  return out;
}

function readHeaders(b) {
  const v = new DataView(b.buffer, b.byteOffset, b.byteLength);
  let o = 0;
  const next = () => {
    const n = v.getUint32(o, true);
    const s = dec.decode(b.subarray(o + 4, o + 4 + n));
    o += 4 + n;
    return s;
  };
  const count = v.getUint32(0, true);
  o = 4;
  // A list of pairs: Response and fetch take it as it is, and a Headers
  // object would cost a call for each header.
  const h = new Array(count);
  for (let i = 0; i < count; i++) {
    const k = next();
    h[i] = [k, next()];
  }
  return [h, o];
}

// ---- calls into Go ----

// stopped is the error that ended the Go program (an exit, a fatal error
// such as a stack overflow, a trap), or null. The runtime's state is gone
// then, and a later call into Go runs on what is left of it ("two
// goroutines wait for idle"). So every call into Go goes through call, and
// after a stop the Worker refuses events: requests get a 500, WebSockets
// are closed, and no timer or alarm calls Go. A new isolate starts the
// program again.
let stopped = null;

function call(f) {
  if (stopped) throw stopped;
  try {
    return f();
  } catch (e) {
    stop(e);
    throw e;
  }
}

function stop(e) {
  if (stopped) return;
  stopped = e;
  console.error("marmot: the Go program stopped (" + ((e && e.message) || e) + "). This isolate refuses later events.");
  if (timer !== null) clearTimeout(timer);
  timer = null;
  for (const id of contexts.keys()) release(id);
  for (const s of sockets.values()) {
    try {
      s.ws.close(1011, "the Go program stopped");
    } catch {}
  }
  sockets.clear();
  // Each request ends in its own context: this one now, the others at
  // their next poll.
  const r = requests.get(current);
  if (r) flush(r);
}

// ---- request contexts ----
//
// workerd runs each request in its own context and runs a continuation
// only in the context that made the promise. Go does not know about
// contexts: an event of request B can run the goroutine of request A (a
// lock or a channel that B releases), and A's handler then writes A's
// response inside B's event. workerd cancels A as hung when A has no
// event of its own pending, and a stream that B makes cannot be A's body.
// So:
//
//   - Response calls from Go only queue on the request (r.ops). The
//     queue is delivered in the request's own context: at once when Go
//     runs in it, else at the request's next poll.
//   - A request that waits with no promise of its own pending keeps a
//     poll timer in its own context. The poll delivers the queue and keeps
//     the request live. It backs off from POLL_MIN_MS to POLL_MAX_MS while
//     nothing arrives: a wake costs CPU time, which Workers bills. While
//     the request's own promise (a D1 query) is pending, it needs no poll:
//     workerd does not cancel it, and the promise's answer delivers the
//     queue.
//   - A promise that Go starts (KV, D1, fetch) keeps the context that
//     made it alive until it settles (waitUntil), or its continuation,
//     the answer to Go, is lost when that request ends first.
//   - Go's timeout runs in the context that set it. A request whose
//     response has ended keeps its context alive for that timeout
//     (waitUntil), for LINGER_MS at most: a time.AfterFunc after the
//     response runs on time with no later request. A timeout past that
//     never fires in its context: a poll that finds it overdue runs Go in
//     its own context.
const POLL_MIN_MS = 1;
const POLL_MAX_MS = 50;

// run runs f, a call into Go, as an event of context c: it sets Go's
// next timeout from c, then delivers what Go queued for c's own request.
function run(c, f) {
  const prev = current;
  current = c;
  try {
    after(call(f));
  } finally {
    current = prev;
    const r = requests.get(c);
    if (r) flush(r);
  }
}

// flush delivers r's queued response calls. It runs in r's context only.
function flush(r) {
  if (r.aborted) {
    // The client went away: drop what Go writes, end at its end.
    const end = r.ops.some((op) => op.end);
    r.ops.length = 0;
    if (end) {
      if (r.writer) r.writer.close().catch(() => {});
      else r.resolve(new Response(null, { status: 499 }));
      finish(r);
    }
    return;
  }
  if (stopped && !r.ended) {
    if (r.writer) r.writer.abort(stopped).catch(() => {});
    else r.resolve(new Response(stoppedText(), { status: 500 }));
    r.ops.length = 0;
    finish(r);
    return;
  }
  if (r.reads.length > 0) pump(r);
  if (r.ops.length === 0) return;
  r.wait = POLL_MIN_MS;
  if (whole(r)) {
    // The status, the body and the end in one queue: one Response with
    // the bytes, no stream. The client gets a Content-Length, as from
    // net/http for a handler that returns before its buffer fills.
    const op = r.ops[0];
    let body = null;
    if (r.ops.length > 2 && !(op.status === 204 || op.status === 304 || r.method === "HEAD")) {
      const chunks = [];
      for (let i = 1; i < r.ops.length - 1; i++) chunks.push(r.ops[i].chunk);
      body = chunks.length === 1 ? chunks[0] : concat(chunks);
    }
    r.ops.length = 0;
    r.resolve(new Response(body, { status: op.status, headers: op.headers }));
    finish(r);
    return;
  }
  for (const op of r.ops) {
    if (op.flush) continue;
    if (op.status !== undefined) {
      const { readable, writable } = new TransformStream();
      r.writer = writable.getWriter();
      const nobody = op.status === 204 || op.status === 304 || r.method === "HEAD";
      r.resolve(new Response(nobody ? null : readable, { status: op.status, headers: op.headers }));
    } else if (op.chunk) {
      r.writer.write(op.chunk);
    } else {
      if (r.writer) r.writer.close();
      else r.resolve(new Response(null, { status: 200 }));
      finish(r);
    }
  }
  r.ops.length = 0;
}

// whole reports whether r's queue holds its whole response: the status
// first, the end last, and no Flush or Transfer-Encoding of the handler's,
// which ask for a stream.
function whole(r) {
  const ops = r.ops;
  if (r.writer || ops[0].status === undefined || !ops[ops.length - 1].end || ops[0].te) return false;
  for (let i = 1; i < ops.length - 1; i++) if (ops[i].flush) return false;
  return true;
}

function finish(r) {
  r.ended = true;
  if (r.reader) r.reader.cancel().catch(() => {});
  r.reader = null;
  requests.delete(r.id);
  if (r.poll !== null) clearTimeout(r.poll);
  r.poll = null;
  r.done();
}

// arm starts r's poll when r waits with no promise of its own pending.
function arm(r) {
  if (r.ended || r.aborted || r.poll !== null || stopped) return;
  const c = contexts.get(r.id);
  if (c && c.pending > 0) return;
  poll(r);
}

// abort runs when r's client goes away (request.signal): Go's context for
// r is cancelled, the poll stops, and what Go still writes for r is
// dropped. A handler that waits on its context ends; one that does not
// costs no CPU while it waits.
function abort(r) {
  if (r.ended || r.aborted || stopped) return;
  r.aborted = true;
  if (r.poll !== null) clearTimeout(r.poll);
  r.poll = null;
  r.ops.length = 0;
  run(r.id, () => ex.marmot_workers_cancel(r.id));
}

// poll wakes r in its own context until its response has ended.
function poll(r) {
  r.poll = setTimeout(() => {
    r.poll = null;
    if (!stopped && timer !== null && timerAt < Date.now()) {
      // Go's timeout is overdue: the request that set it has ended.
      clearTimeout(timer);
      timer = null;
      timerAt = Infinity;
      release(timerOwner);
      run(r.id, () => ex.marmot_host_tick());
    }
    flush(r);
    r.wait = Math.min(r.wait * 2, POLL_MAX_MS);
    arm(r);
  }, r.wait);
}

const stoppedText = () => "the Go program stopped: " + ((stopped && stopped.message) || stopped) + "\n";

// ---- calls from Go ----

// after runs an export's returned idle state: a timeout for Go's next
// timer.
function after(ns) {
  if (stopped) return;
  ns = Number(ns);
  if (objectState && sockets.size > 0 && (ns < 0 || ns / 1e6 > KEEP_MS)) ns = KEEP_MS * 1e6;
  if (ns < 0) return;
  // Whole milliseconds, rounded up: workerd's clock moves in whole
  // milliseconds and stands still while code runs. A timeout of 16.7 ms
  // fires when the clock shows 16 ms, before Go's timer is due, and Go
  // asks again for 0.7 ms: a busy loop of calls until the clock moves.
  const ms = Math.ceil(ns / 1e6);
  const at = Date.now() + ms;
  if (timer !== null && timerAt <= at) return;
  if (objectState && ms >= ALARM_MS) {
    const now = Date.now();
    if (alarmAt > now && alarmAt <= at) return;
    try {
      objectState.storage.setAlarm(at);
      alarmAt = at;
      return;
    } catch (e) {
      // Not in the object's context: a timeout as in the Worker.
    }
  }
  if (timer !== null) clearTimeout(timer);
  if (timerOwner !== current) release(timerOwner);
  timerAt = at;
  timerOwner = current;
  hold(current, at);
  timer = setTimeout(() => {
    timer = null;
    timerAt = Infinity;
    const owner = timerOwner;
    run(owner, () => ex.marmot_host_tick());
    if (timer === null || timerOwner !== owner) release(owner);
  }, ms);
}

// hold keeps the context of request id alive (waitUntil) while Go's
// timeout due at "at" is pending, if its response has ended and "at"
// falls in its linger time; release lets it end. A live request needs no
// hold, and a context of no request (0) has none.
function hold(id, at) {
  const c = contexts.get(id);
  if (!c || !c.ended) return;
  if (at > c.endAt + LINGER_MS) {
    release(id);
    return;
  }
  if (c.hold) return;
  const p = new Promise((res) => (c.hold = res));
  c.ctx.waitUntil(p);
}

function release(id) {
  const c = contexts.get(id);
  if (!c) return;
  if (c.wake !== null) {
    try {
      clearTimeout(c.wake);
    } catch {}
    c.wake = null;
  }
  if (backup === id) backup = 0;
  if (!c.hold) return;
  c.hold();
  c.hold = null;
  if (c.ended && c.pending === 0) contexts.delete(id);
}

// backup is the latest ended request that keeps a wake of its own for
// Go's timeout, which another context owns. JavaScript sees only Go's
// next timeout: when it runs, the owner context asks for the next one,
// which can fall after the owner's linger time but in a later request's.
// The later request then runs it in its own context. One backup at most:
// the latest ended request has the longest linger time left.
let backup = 0;

// guard runs when request id has ended without owning Go's timeout.
function guard(id) {
  const c = contexts.get(id);
  if (!c || timer === null || timerOwner === id || timerAt > c.endAt + LINGER_MS) return;
  if (backup !== 0 && backup !== id && backup !== timerOwner) release(backup);
  backup = id;
  rewake(id);
}

// rewake sets backup id's wake at Go's timeout. It runs in id's context.
// The context of id can end while its wake waits (release, or the last
// host call of an ended request): then rewake arms nothing.
function rewake(id) {
  const c = contexts.get(id);
  if (!c) {
    if (backup === id) backup = 0;
    return;
  }
  hold(id, timerAt);
  c.wake = setTimeout(() => {
    c.wake = null;
    if (!stopped && timer !== null && timerAt <= Date.now()) {
      // The owner's timeout did not run: its context has ended.
      try {
        clearTimeout(timer);
      } catch {}
      timer = null;
      timerAt = Infinity;
      const owner = timerOwner;
      run(id, () => ex.marmot_host_tick());
      if (owner !== id && (timer === null || timerOwner !== owner)) release(owner);
    }
    if (!stopped && contexts.get(id) === c && timer !== null && timerOwner !== id && timerAt <= c.endAt + LINGER_MS) return rewake(id);
    if (backup === id) backup = 0;
    if (timer === null || timerOwner !== id) release(id);
  }, Math.max(0, timerAt - Date.now()));
}

// track keeps the result of promise p under a new handle and calls Go when
// it settles.
function track(p) {
  const h = nextHandle++;
  const owner = current;
  const c = contexts.get(owner);
  if (c) c.pending++;
  const settled = p
    .then(
      (r) => results.set(h, r),
      (e) => results.set(h, { status: 2, bytes: enc.encode(String(e && e.message ? e.message : e)) }),
    )
    .then(() => {
      if (c) c.pending--;
      if (!stopped) run(owner, () => ex.marmot_host_complete(h));
    })
    .finally(() => {
      if (c && c.pending === 0 && c.ended && !c.hold) contexts.delete(owner);
      const r = requests.get(owner);
      if (r) arm(r);
    });
  if (c) c.ctx.waitUntil(settled.catch(() => {}));
  return h;
}

const value = (b) => ({ status: 0, bytes: b });
const kv = (p, n) => {
  const ns = env[str(p, n)];
  if (!ns) throw new Error("no KV binding " + str(p, n));
  return ns;
};

// ---- D1 (workers/d1.go has the record format) ----

const d1 = (p, n) => {
  const db = env[str(p, n)];
  if (!db) throw new Error("no D1 binding " + str(p, n));
  return db;
};

// d1Stmts reads count statements from rec at o and prepares them on db.
function d1Stmts(db, rec, o, count) {
  const v = new DataView(rec.buffer, rec.byteOffset, rec.byteLength);
  const out = [];
  for (let i = 0; i < count; i++) {
    const sn = v.getUint32(o, true);
    const sql = dec.decode(rec.subarray(o + 4, o + 4 + sn));
    o += 4 + sn;
    const na = v.getUint32(o, true);
    o += 4;
    const args = [];
    for (let j = 0; j < na; j++) {
      const tag = rec[o++];
      if (tag === 0) args.push(null);
      else if (tag === 1) (args.push(Number(v.getBigInt64(o, true))), (o += 8));
      else if (tag === 2) (args.push(v.getFloat64(o, true)), (o += 8));
      else {
        const n = v.getUint32(o, true);
        const b = rec.slice(o + 4, o + 4 + n);
        args.push(tag === 3 ? dec.decode(b) : b.buffer);
        o += 4 + n;
      }
    }
    out.push(db.prepare(sql).bind(...args));
  }
  return out;
}

// d1Out builds the records d1.go reads.
class d1Out {
  // One growing buffer and one DataView for the whole record: a value
  // costs no allocation of its own (the record of a 100-row page had
  // about 900 small arrays and a BigInt per integer).
  buf = new Uint8Array(1024);
  dv = new DataView(this.buf.buffer);
  n = 0;
  room(k) {
    if (this.n + k <= this.buf.length) return;
    let c = this.buf.length * 2;
    while (c < this.n + k) c *= 2;
    const b = new Uint8Array(c);
    b.set(this.buf.subarray(0, this.n));
    this.buf = b;
    this.dv = new DataView(b.buffer);
  }
  u8(v) {
    this.room(1);
    this.buf[this.n++] = v;
  }
  u32(v) {
    this.room(4);
    this.dv.setUint32(this.n, v, true);
    this.n += 4;
  }
  // i64 writes an int64: a bigint, or a number that is a safe integer
  // (as two 32-bit halves, without a BigInt).
  i64(v) {
    this.room(8);
    if (typeof v === "bigint") this.dv.setBigInt64(this.n, v, true);
    else {
      const hi = Math.floor(v / 4294967296);
      this.dv.setUint32(this.n, v - hi * 4294967296, true);
      this.dv.setInt32(this.n + 4, hi, true);
    }
    this.n += 8;
  }
  f64(v) {
    this.room(8);
    this.dv.setFloat64(this.n, v, true);
    this.n += 8;
  }
  // str appends tag (when given), the UTF-8 length and the UTF-8 of s.
  str(tag, s) {
    if (tag !== undefined) this.u8(tag);
    this.room(4 + 3 * s.length);
    const at = this.n;
    const { written } = enc.encodeInto(s, this.buf.subarray(at + 4));
    this.dv.setUint32(at, written, true);
    this.n = at + 4 + written;
  }
  bytes(tag, b) {
    this.u8(tag);
    this.u32(b.length);
    this.room(b.length);
    this.buf.set(b, this.n);
    this.n += b.length;
  }
  value(x) {
    if (x === null || x === undefined) this.u8(0);
    else if (typeof x === "bigint") {
      const f = Number(x);
      if (Number.isSafeInteger(f)) (this.u8(1), this.i64(x));
      else (this.u8(5), this.f64(f));
    } else if (typeof x === "number") {
      if (!Number.isInteger(x)) (this.u8(2), this.f64(x));
      else if (Number.isSafeInteger(x)) (this.u8(1), this.i64(x));
      else (this.u8(5), this.f64(x));
    } else if (typeof x === "string") this.str(3, x);
    else if (typeof x === "boolean") (this.u8(1), this.i64(x ? 1 : 0));
    else if (Array.isArray(x)) this.bytes(4, Uint8Array.from(x));
    else if (x instanceof ArrayBuffer) this.bytes(4, new Uint8Array(x));
    else if (ArrayBuffer.isView(x)) this.bytes(4, new Uint8Array(x.buffer, x.byteOffset, x.byteLength));
    else this.str(3, String(x));
  }
  // result appends changes and the last row id: two int64s, no tags.
  result(r) {
    const m = (r && r.meta) || {};
    this.i64(BigInt(m.changes || 0));
    this.i64(BigInt(m.last_row_id || 0));
  }
  done() {
    return value(this.buf.subarray(0, this.n));
  }
}

async function d1Query(db, rec, mode) {
  const [stmt] = d1Stmts(db, rec, 0, 1);
  const o = new d1Out();
  if (mode === 1) {
    o.result(await stmt.run());
    return o.done();
  }
  const [cols = [], ...rows] = await stmt.raw({ columnNames: true });
  o.u32(cols.length);
  for (const c of cols) o.str(undefined, c);
  o.u32(rows.length);
  for (const r of rows) for (const x of r) o.value(x);
  return o.done();
}

async function d1Batch(db, rec) {
  const count = new DataView(rec.buffer, rec.byteOffset).getUint32(0, true);
  const rs = await db.batch(d1Stmts(db, rec, 4, count));
  const o = new d1Out();
  for (const r of rs) o.result(r);
  return o.done();
}

const workers = {
  req_record: (id, p, n) => copyOut(requests.get(id).record, p, n),
  req_body: (id, p, n) => copyOut(requests.get(id).body, p, n),
  // req_read asks for the next chunk of a streamed body: a handle, or -1
  // when the request has no streamed body (any more).
  req_read: (id) => {
    const r = requests.get(id);
    if (!r || !r.reader) return -1;
    const h = nextHandle++;
    r.reads.push(h);
    if (current === id) pump(r);
    else arm(r);
    return h;
  },
  // The response calls only queue: run() delivers the queue when Go
  // returns, so a response that Go starts and ends in one call goes out
  // whole (flush).
  resp_start(id, status, hp, hn) {
    const [headers] = readHeaders(bytes(hp, hn));
    let te = false;
    for (const [k] of headers) if (k.length === 17 && k.toLowerCase() === "transfer-encoding") te = true;
    requests.get(id).ops.push({ status, headers, te });
  },
  // n 0 is the handler's Flush: the response streams from there.
  resp_write(id, p, n) {
    requests.get(id).ops.push(n === 0 ? { flush: true } : { chunk: bytes(p, n) });
  },
  resp_end(id) {
    requests.get(id).ops.push({ end: true });
  },
  env_get(np, nn, p, n) {
    const v = env[str(np, nn)];
    return typeof v === "string" ? copyOut(enc.encode(v), p, n) : -1;
  },
  log: (p, n) => console.log(str(p, n).replace(/\n$/, "")),
  kv_get: (bp, bn, kp, kn) =>
    track(kv(bp, bn).get(str(kp, kn), "arrayBuffer").then((v) => (v === null ? { status: 1, bytes: new Uint8Array() } : value(new Uint8Array(v))))),
  kv_put: (bp, bn, kp, kn, vp, vn, ttl) =>
    track(kv(bp, bn).put(str(kp, kn), bytes(vp, vn), ttl > 0n ? { expirationTtl: Number(ttl) } : {}).then(() => value(new Uint8Array()))),
  kv_delete: (bp, bn, kp, kn) => track(kv(bp, bn).delete(str(kp, kn)).then(() => value(new Uint8Array()))),
  d1_query: (bp, bn, rp, rn, mode) => {
    const rec = bytes(rp, rn);
    return track(Promise.resolve().then(() => d1Query(d1(bp, bn), rec, mode)));
  },
  d1_batch: (bp, bn, rp, rn) => {
    const rec = bytes(rp, rn);
    return track(Promise.resolve().then(() => d1Batch(d1(bp, bn), rec)));
  },
  fetch(rp, rn, bp, bn) {
    const rec = bytes(rp, rn);
    const v = new DataView(rec.buffer);
    let o = 0;
    const next = () => {
      const n = v.getUint32(o, true);
      const s = dec.decode(rec.subarray(o + 4, o + 4 + n));
      o += 4 + n;
      return s;
    };
    const method = next(), url = next();
    const [headers] = readHeaders(rec.subarray(o));
    const body = bn > 0 ? bytes(bp, bn) : undefined;
    return track(
      fetch(url, { method, headers, body }).then(async (res) => {
        const b = new Uint8Array(await res.arrayBuffer());
        putU32(res.status);
        putHeaders(res.headers);
        return value(recEnd(b));
      }),
    );
  },
  ws_listen(p, n) {
    const path = str(p, n);
    if (listening.has(path)) return -1;
    listening.set(path, { queue: [], wake: null });
    return 0;
  },
  ws_unlisten: (p, n) => listening.delete(str(p, n)),
  ws_accept(p, n) {
    const l = listening.get(str(p, n));
    if (!l) return -1;
    return park(l, l.queue.length > 0, () => {
      if (!l.queue.length) return { status: 1, bytes: new Uint8Array() };
      const { id, remote } = l.queue.shift();
      putU32(id);
      putString(remote);
      return value(recEnd());
    });
  },
  ws_recv(id) {
    const s = sockets.get(id);
    if (!s) return -1;
    return park(s, s.queue.length > 0 || s.closed, () => (s.queue.length ? value(new Uint8Array()) : { status: 1, bytes: new Uint8Array() }));
  },
  ws_peek: (id, p, n) => copyOut(sockets.get(id).queue[0], p, n),
  ws_pop: (id) => sockets.get(id).queue.shift(),
  ws_send(id, p, n) {
    const s = sockets.get(id);
    if (!s || s.closed) return -1;
    try {
      s.ws.send(bytes(p, n));
    } catch {
      return -1;
    }
    return 0;
  },
  ws_close(id) {
    const s = sockets.get(id);
    if (!s) return;
    sockets.delete(id);
    s.closed = true;
    try {
      s.ws.close(1000);
    } catch {}
  },
};

// ---- WebSockets (workers.Listen) ----

const listening = new Map(); // path -> { queue: accepted sockets, wake }
const sockets = new Map(); // id -> { ws, queue: messages, closed, wake }
let nextSocket = 1;

// park returns a handle for Go's wait on o (a listener or a socket). The
// answer runs in the context of the event that makes it: the upgrade or
// the message. workerd does not run a promise continuation in a request
// other than the one that made the promise, so a promise from Go's
// Accept at startup would never resume Go. Go runs only inside calls from
// this file, so the event calls Go directly. When ready is set (an event
// is queued already), Go is answered after the current call returns.
// A waiter that Go gave up (a deadline) is answered first with status 1,
// and Go drops its handle.
function park(o, ready, give) {
  const h = nextHandle++;
  const answer = (r) => {
    if (stopped) return;
    results.set(h, r);
    after(call(() => ex.marmot_host_complete(h)));
  };
  if (o.wake) {
    const old = o.wake;
    o.wake = null;
    queueMicrotask(() => old(true));
  }
  if (ready) queueMicrotask(() => answer(give()));
  else
    o.wake = (abandoned) => {
      o.wake = null;
      answer(abandoned ? { status: 1, bytes: new Uint8Array() } : give());
    };
  return h;
}

const isUpgrade = (request) => (request.headers.get("Upgrade") || "").toLowerCase() === "websocket";

// upgrade accepts the WebSocket of request for Go's listener at its path.
function upgrade(request) {
  const l = listening.get(new URL(request.url).pathname);
  const [client, server] = Object.values(new WebSocketPair());
  // Binary messages as ArrayBuffers: with the standard binary type
  // (compatibility dates from 2025), workerd gives Blobs by default, and
  // reading a Blob needs a promise, so the order of messages could change.
  server.binaryType = "arraybuffer";
  const id = nextSocket++;
  const s = { ws: server, queue: [], closed: false, wake: null };
  sockets.set(id, s);
  if (objectState) {
    // The hibernation API: the object's webSocket* methods get the events.
    objectState.acceptWebSocket(server);
    server.serializeAttachment({ id, instance });
  } else {
    server.accept();
    server.addEventListener("message", (ev) => message(s, ev.data));
    server.addEventListener("close", () => closed(s));
    server.addEventListener("error", () => closed(s));
  }
  l.queue.push({ id, remote: request.headers.get("Cf-Connecting-Ip") || "" });
  if (l.wake) l.wake();
  return new Response(null, { status: 101, webSocket: client });
}

// message queues WebSocket message d for Go.
function message(s, d) {
  if (typeof d === "string") s.queue.push(enc.encode(d));
  else if (d instanceof ArrayBuffer) s.queue.push(new Uint8Array(d));
  else {
    // Never a silent empty message: Go would read nothing and wait.
    console.error("marmot: a WebSocket message of an unknown type:", Object.prototype.toString.call(d));
    s.ws.close(1003, "unsupported message type");
    return;
  }
  if (s.wake) s.wake();
}

function closed(s) {
  s.closed = true;
  if (s.wake) s.wake();
}

// instance names this copy of the module. A hibernated object's sockets
// keep the instance that accepted them in their attachment: after a
// restart, Go's sessions are gone, and such a socket is closed.
const instance = Math.random().toString(36).slice(2);

// refuse closes ws when the Go program has stopped.
function refuse(ws) {
  if (!stopped) return false;
  try {
    ws.close(1011, "the Go program stopped");
  } catch {}
  return true;
}

// socketOf returns the state of a hibernatable WebSocket ws, or closes ws
// when this instance did not accept it.
function socketOf(ws) {
  const a = ws.deserializeAttachment();
  const s = a && a.instance === instance ? sockets.get(a.id) : undefined;
  if (!s) {
    try {
      ws.close(1012, "the server restarted");
    } catch {}
  }
  return s;
}

// The results of host calls that waited for a promise (internal/hostcall).
const marmot_host = {
  result_status: (h) => results.get(h).status,
  result_read: (h, p, n) => copyOut(results.get(h).bytes, p, n),
  result_drop: (h) => results.delete(h),
};

// ---- the Worker ----

// The module starts in the global scope, which workerd runs once per
// isolate and counts against the startup limit, not against a request's
// CPU time: instantiation, the Go runtime and the package initializers,
// and main (which registers the handlers).
let atStartup = true;
{
  const imports = { wasi_snapshot_preview1: new Proxy(wasi, { get: (t, k) => t[k] || (() => ENOSYS) }), workers, marmot_host };
  ex = new WebAssembly.Instance(wasm, imports).exports;
  call(() => ex._initialize());
  // Go runs the request code once on a made-up request (no handler, no
  // host call), so that the first request does not pay to compile it.
  if (ex.marmot_workers_warm) call(() => ex.marmot_workers_warm());
}
atStartup = false;

// The goroutines that main started (a listener's Accept loop) have not run
// yet: _initialize returns when main does, and Go runs only in calls from
// this file. A request runs them on its way into Go, but an upgrade calls
// Go only when Accept waits already. So the first request of an isolate
// (always an upgrade for a Durable Object) runs Go's ready goroutines
// first, inside the request, where timers and crypto.getRandomValues work.
let goStarted = false;

// handle runs request: a WebSocket for a listener, or Go's handler.
async function handle(request, bindings, ctx) {
  if (stopped) return new Response(stoppedText(), { status: 500 });
  env = bindings;
  if (!goStarted && isUpgrade(request)) {
    goStarted = true;
    after(call(() => ex.marmot_host_tick()));
  }
  if (isUpgrade(request) && listening.has(new URL(request.url).pathname)) return upgrade(request);
  // The body first: the record is built with no wait (recEnd).
  let body = await readBody(request);
  let reader = null;
  if (body === null) {
    // A body larger than maxBody, or of unknown length, streams.
    reader = request.body.getReader();
    body = new Uint8Array();
  }
  putLatin1(request.method);
  putLatin1(request.url);
  putHeaders(request.headers);
  // The record ends with the length of a streamed body ("-1": unknown), or
  // "" when the body is read whole.
  putLatin1(reader === null ? "" : request.headers.get("Content-Length") || "-1");
  return dispatch(recEnd(), body, request.method, ctx, reader, request.signal, (id) => ex.marmot_workers_request(id));
}

// dispatch starts one event of Go's: a request, or a cron run (as a
// request with no body). enter(id) calls the export that runs Go's
// handler. The promise is the response that Go writes.
function dispatch(record, body, method, ctx, reader, signal, enter) {
  const id = nextId++;
  let done;
  const finished = new Promise((r) => (done = r));
  if (ctx) {
    // The context lives while the response streams and while promises
    // that Go started in it are pending.
    ctx.waitUntil(finished);
    const c = { ctx, pending: 0, ended: false, endAt: 0, hold: null, wake: null };
    contexts.set(id, c);
    finished.then(() => {
      c.ended = true;
      c.endAt = Date.now();
      if (timer !== null && timerOwner === id) hold(id, timerAt);
      else guard(id);
      if (c.pending === 0 && !c.hold) contexts.delete(id);
    });
  }
  return new Promise((resolve, reject) => {
    const r = {
      id, record, body, method, resolve, reject, done,
      writer: null, ops: [], ended: false, aborted: false, poll: null, wait: POLL_MIN_MS,
      reader, reads: [],
    };
    requests.set(id, r);
    // request.signal aborts when the client goes away (workerd with the
    // enable_request_signal compatibility flag).
    if (signal && ex.marmot_workers_cancel) signal.addEventListener("abort", () => abort(r), { once: true });
    try {
      if (!goStarted) {
        goStarted = true;
        run(id, () => ex.marmot_host_tick());
      }
      if (!r.ended) run(id, () => enter(id));
    } catch (e) {
      if (!r.ended) {
        requests.delete(id);
        done();
        reject(e);
      }
      return;
    }
    arm(r);
  });
}

// scheduled runs a cron trigger: Go's handler of workers.OnSchedule gets
// the cron and the scheduled time. Go answers 200, or 500 with the
// error; then the run fails.
async function scheduled(controller, bindings, ctx) {
  if (stopped) throw stopped;
  env = bindings;
  putString(controller.cron || "");
  putString(String(controller.scheduledTime || Date.now()));
  const res = await dispatch(recEnd(), new Uint8Array(), "SCHEDULED", ctx, null, null, (id) => ex.marmot_workers_scheduled(id));
  if (res.status !== 200) throw new Error(await res.text());
}

export default {
  fetch(request, bindings, ctx) {
    // WebSockets of a listener live in a Durable Object when the Worker
    // has one: the object named by the path.
    const ns = bindings.MARMOT_OBJECT;
    if (ns && isUpgrade(request) && listening.has(new URL(request.url).pathname)) {
      return ns.get(ns.idFromName(new URL(request.url).pathname)).fetch(request);
    }
    return handle(request, bindings, ctx);
  },
  scheduled,
};

// MarmotObject is the Durable Object class for the WebSockets of
// workers.Listen. Its isolate runs the same Go program.
export class MarmotObject {
  constructor(state, bindings) {
    this.state = state;
    this.bindings = bindings;
    objectState = state;
  }
  fetch(request) {
    return handle(request, this.bindings, null);
  }
  webSocketMessage(ws, d) {
    if (refuse(ws)) return;
    const s = socketOf(ws);
    if (s) message(s, d);
  }
  webSocketClose(ws) {
    if (refuse(ws)) return;
    const s = socketOf(ws);
    if (s) closed(s);
  }
  webSocketError(ws) {
    if (refuse(ws)) return;
    const s = socketOf(ws);
    if (s) closed(s);
  }
  alarm() {
    alarmAt = Infinity;
    if (stopped) return;
    env = this.bindings;
    // A test hook (tests/workers/ssh/run.sh): with the Worker var
    // MARMOT_TEST_ALARMS set, each alarm that calls Go says so in the log.
    if (this.bindings["MARMOT_TEST_ALARMS"]) console.error("marmot: an alarm calls Go");
    after(call(() => ex.marmot_host_tick()));
  }
}