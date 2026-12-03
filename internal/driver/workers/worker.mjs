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
import wasm from "./app.wasm";

const enc = new TextEncoder();
const dec = new TextDecoder();

let ex = null; // the instance's exports
let env = {}; // the bindings of the latest request
const requests = new Map(); // id -> request state
const results = new Map(); // handle -> { status, bytes }
let nextId = 1;
let nextHandle = 1;
let timer = null;
let timerAt = Infinity;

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
const lines = ["", "", ""];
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
    view().setUint32(pn, 0, true);
    view().setUint32(pb, 0, true);
    return ESUCCESS;
  },
  environ_get: () => ESUCCESS,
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
      lines[fd] += str(p, len);
      total += len;
    }
    // console.log takes whole lines.
    let k;
    while ((k = lines[fd].indexOf("\n")) >= 0) {
      (fd === 1 ? console.log : console.error)(lines[fd].slice(0, k));
      lines[fd] = lines[fd].slice(k + 1);
    }
    v.setUint32(pw, total, true);
    return ESUCCESS;
  },
  fd_read: () => EBADF,
  fd_close: () => ESUCCESS,
  fd_seek: () => ESUCCESS,
  fd_sync: () => ESUCCESS,
  fd_fdstat_get(fd, p) {
    if (fd > 2) return EBADF;
    const v = view();
    v.setUint8(p, 2);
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

function putString(parts, s) {
  const b = typeof s === "string" ? enc.encode(s) : s;
  const n = new Uint8Array(4);
  new DataView(n.buffer).setUint32(0, b.length, true);
  parts.push(n, b);
}

function putHeaders(parts, headers) {
  const list = [...headers];
  const n = new Uint8Array(4);
  new DataView(n.buffer).setUint32(0, list.length, true);
  parts.push(n);
  for (const [k, v] of list) {
    putString(parts, k);
    putString(parts, v);
  }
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
  const h = new Headers();
  for (let i = 0; i < count; i++) {
    const k = next();
    h.append(k, next());
  }
  return [h, o];
}

// ---- calls from Go ----

// after runs an export's returned idle state: a timeout for Go's next
// timer.
function after(ns) {
  ns = Number(ns);
  if (ns < 0) return;
  const at = Date.now() + ns / 1e6;
  if (timer !== null && timerAt <= at) return;
  if (timer !== null) clearTimeout(timer);
  timerAt = at;
  timer = setTimeout(() => {
    timer = null;
    timerAt = Infinity;
    after(ex.marmot_host_tick());
  }, Math.max(0, ns / 1e6));
}

// track keeps the result of promise p under a new handle and calls Go when
// it settles.
function track(p) {
  const h = nextHandle++;
  p.then(
    (r) => results.set(h, r),
    (e) => results.set(h, { status: 2, bytes: enc.encode(String(e && e.message ? e.message : e)) }),
  ).then(() => after(ex.marmot_host_complete(h)));
  return h;
}

const value = (b) => ({ status: 0, bytes: b });
const kv = (p, n) => {
  const ns = env[str(p, n)];
  if (!ns) throw new Error("no KV binding " + str(p, n));
  return ns;
};

const workers = {
  req_record: (id, p, n) => copyOut(requests.get(id).record, p, n),
  req_body: (id, p, n) => copyOut(requests.get(id).body, p, n),
  resp_start(id, status, hp, hn) {
    const r = requests.get(id);
    const [headers] = readHeaders(bytes(hp, hn));
    const { readable, writable } = new TransformStream();
    r.writer = writable.getWriter();
    const nobody = status === 204 || status === 304 || r.method === "HEAD";
    r.resolve(new Response(nobody ? null : readable, { status, headers }));
  },
  resp_write(id, p, n) {
    const r = requests.get(id);
    r.writer.write(bytes(p, n));
  },
  resp_end(id) {
    const r = requests.get(id);
    requests.delete(id);
    if (r.writer) r.writer.close();
    else r.resolve(new Response(null, { status: 200 }));
    r.done();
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
        const parts = [];
        const s = new Uint8Array(4);
        new DataView(s.buffer).setUint32(0, res.status, true);
        parts.push(s);
        putHeaders(parts, res.headers);
        parts.push(new Uint8Array(await res.arrayBuffer()));
        return value(concat(parts));
      }),
    );
  },
};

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
  ex._initialize();
}
atStartup = false;

export default {
  async fetch(request, bindings, ctx) {
    env = bindings;
    const parts = [];
    putString(parts, request.method);
    putString(parts, request.url);
    putHeaders(parts, request.headers);
    const body = request.body ? new Uint8Array(await request.arrayBuffer()) : new Uint8Array();
    const id = nextId++;
    let done;
    ctx.waitUntil(new Promise((r) => (done = r)));
    return new Promise((resolve, reject) => {
      requests.set(id, { record: concat(parts), body, method: request.method, resolve, reject, done, writer: null });
      try {
        after(ex.marmot_workers_request(id));
      } catch (e) {
        requests.delete(id);
        done();
        reject(e);
      }
    });
  },
};
