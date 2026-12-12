// host.mjs: runs a wasip1 program under Node's WASI with standard input as
// the /play worker gives it: a thread reads fd 0 into a SharedArrayBuffer
// ring, and the program's fd_read and poll_oneoff on fd 0 wait on the ring
// with Atomics.wait.
//
//   node tests/wasm/stdin/host.mjs PROG.wasm
//
// fd_fdstat_set_flags(0, NONBLOCK) succeeds. An empty fd 0 returns EAGAIN
// only to a module whose marmot.features section has a "netpoll" line, as
// on /play, or to every module with STDIN_EAGAIN=always; otherwise fd_read
// waits for data. poll_oneoff takes fd_read on fd 0 (ready with data or at
// EOF, flags 1 at EOF), fd_read and fd_write on other descriptors (ready at
// once) and relative clocks.
import { readFileSync } from "node:fs";
import { basename } from "node:path";
import { Worker } from "node:worker_threads";
import { drainWrites } from "../stdio.mjs";

process.removeAllListeners("warning");
const { WASI } = await import("node:wasi");

const prog = process.argv[2];
const module = await WebAssembly.compile(readFileSync(prog));
const features = WebAssembly.Module.customSections(module, "marmot.features");
const polls = features.length > 0 && new TextDecoder().decode(features[0]).split("\n").includes("netpoll");
const eagainOK = process.env.STDIN_EAGAIN === "always" || polls;

// The ring: h[0] bytes written, h[1] bytes read, h[2] EOF, h[3] a counter
// that changes on every write (Atomics.wait waits on it).
const CAP = 1 << 16;
const sab = new SharedArrayBuffer(16 + CAP);
const h = new Int32Array(sab, 0, 4);
const ring = new Uint8Array(sab, 16);
const reader = new Worker(
  `const { workerData } = require("node:worker_threads");
  const fs = require("node:fs");
  const h = new Int32Array(workerData, 0, 4), ring = new Uint8Array(workerData, 16);
  const buf = Buffer.alloc(4096);
  for (;;) {
    let n = 0;
    try { n = fs.readSync(0, buf, 0, buf.length, null); } catch (e) { n = 0; }
    if (n === 0) { Atomics.store(h, 2, 1); Atomics.add(h, 3, 1); Atomics.notify(h, 3); break; }
    while (Atomics.load(h, 0) + n - Atomics.load(h, 1) > ring.length) Atomics.wait(h, 3, Atomics.load(h, 3), 10);
    const w = Atomics.load(h, 0);
    for (let i = 0; i < n; i++) ring[(w + i) % ring.length] = buf[i];
    Atomics.store(h, 0, w + n); Atomics.add(h, 3, 1); Atomics.notify(h, 3);
  }`,
  { eval: true, workerData: sab },
);
reader.unref();

const avail = () => Atomics.load(h, 0) - Atomics.load(h, 1);
const eof = () => Atomics.load(h, 2) === 1;
// wait blocks until the ring changes or ms pass (ms < 0: no limit).
const wait = (ms) => Atomics.wait(h, 3, Atomics.load(h, 3), ms < 0 ? Infinity : ms);

const wasi = new WASI({ version: "preview1", args: [basename(prog)], env: {}, returnOnExit: true });
const base = drainWrites(wasi.getImportObject().wasi_snapshot_preview1);
let mem = null;
const view = () => new DataView(mem.buffer);
const EAGAIN = 6, NONBLOCK = 4;
let nonblock = false;

const imp = {
  ...base,
  fd_fdstat_set_flags(fd, flags) {
    if (fd !== 0) return base.fd_fdstat_set_flags(fd, flags);
    nonblock = (flags & NONBLOCK) !== 0;
    return 0;
  },
  fd_fdstat_get(fd, p) {
    const e = base.fd_fdstat_get(fd, p);
    if (e === 0 && fd === 0) view().setUint16(p + 2, nonblock ? NONBLOCK : 0, true);
    return e;
  },
  fd_read(fd, iovs, n, pn) {
    if (fd !== 0) return base.fd_read(fd, iovs, n, pn);
    for (;;) {
      if (avail() > 0) break;
      if (eof()) {
        view().setUint32(pn, 0, true);
        return 0;
      }
      if (nonblock && eagainOK) return EAGAIN;
      wait(-1);
    }
    const v = view(), u8 = new Uint8Array(mem.buffer);
    let got = 0;
    for (let i = 0; i < n && avail() > 0; i++) {
      const p = v.getUint32(iovs + 8 * i, true), len = v.getUint32(iovs + 8 * i + 4, true);
      const k = Math.min(len, avail()), r = Atomics.load(h, 1);
      for (let j = 0; j < k; j++) u8[p + j] = ring[(r + j) % CAP];
      Atomics.store(h, 1, r + k);
      got += k;
    }
    view().setUint32(pn, got, true);
    return 0;
  },
  poll_oneoff(inp, outp, nsubs, pn) {
    const v0 = view();
    const subs = [];
    let timeout = -1; // ms, the earliest clock
    for (let i = 0; i < nsubs; i++) {
      const s = inp + 48 * i, tag = v0.getUint8(s + 8);
      const sub = { ud: v0.getBigUint64(s, true), tag, fd: v0.getUint32(s + 16, true) };
      if (tag === 0) {
        if (v0.getUint16(s + 40, true) & 1) return 28; // EINVAL: no absolute clocks here
        const ms = Number(v0.getBigUint64(s + 24, true)) / 1e6;
        if (timeout < 0 || ms < timeout) timeout = ms;
      }
      subs.push(sub);
    }
    const start = performance.now();
    for (;;) {
      const ready = subs.filter((s) => s.tag !== 0 && (s.tag === 2 || s.fd !== 0 || avail() > 0 || eof()));
      const left = timeout < 0 ? -1 : timeout - (performance.now() - start);
      const timedOut = timeout >= 0 && left <= 0;
      if (ready.length > 0 || timedOut) {
        const out = ready.length > 0 ? ready : subs.filter((s) => s.tag === 0);
        const v = view();
        out.forEach((s, i) => {
          const e = outp + 32 * i;
          for (let k = 0; k < 32; k += 4) v.setUint32(e + k, 0, true);
          v.setBigUint64(e, s.ud, true);
          v.setUint8(e + 10, s.tag);
          if (s.tag === 1 && s.fd === 0) {
            v.setBigUint64(e + 16, BigInt(avail()), true);
            if (eof() && avail() === 0) v.setUint16(e + 24, 1, true);
          }
        });
        v.setUint32(pn, out.length, true);
        return 0;
      }
      wait(left);
    }
  },
};

const instance = await WebAssembly.instantiate(module, { wasi_snapshot_preview1: imp });
mem = instance.exports.memory;
let code;
try {
  code = wasi.start(instance);
} catch (e) {
  process.stderr.write(`wasm: ${e && e.stack ? e.stack : e}\n`);
  code = 2;
}
process.exit(code ?? 0);
