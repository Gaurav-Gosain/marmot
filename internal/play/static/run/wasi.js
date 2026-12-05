// A WASI preview 1 host for one Go program in a browser (or Node): stdout and stderr go to
// callbacks as they are written, files live in memory (memfs.js), no network; time, sleep and
// random work. Enough for programs built for wasip1/wasm, by marmot or gc.
// runWasi(bytes, { args, env, onStdout(text), onStderr(text), fs, preopens }) resolves to the
// exit code; fs (a MemFS of memfs.js) gives the program files under the preopened paths. With
// no fs the program gets an empty one of its own, with / preopened and /tmp in it, so file
// calls fail as on a real system (os.Open of a missing file: no such file or directory).
// Every call of WASI preview 1 is here: one that cannot work answers with the errno a system
// gives (EBADF for no such descriptor, ENOTSUP, EPERM), never ENOSYS.
// The docs site's /play runs programs with this same file (and run-worker.js), and
// tests/wasm/run.mjs uses it with MARMOT_WASM_HOST=browser, so the conformance programs
// check it.
//
// A program linked with the JSPI runtime (runtime/core WASM_SWITCH=jspi: it imports
// marmot.switch) runs each goroutine on an engine stack of its own: _start and the export
// marmot_gorun are wrapped with WebAssembly.promising, marmot.switch with
// WebAssembly.Suspending. A program linked with the Asyncify runtime runs as before.
// When such a program cannot start (no JSPI in this engine, or instantiate fails),
// runWasi throws a StartError, before the program has run: the caller can run an
// Asyncify build instead.

const ESUCCESS = 0, EBADF = 8, EINVAL = 28, ENOSYS = 52, ENOTDIR = 54, ENOTSUP = 58, ESPIPE = 70;

class Exit extends Error {
  constructor(code) { super('exit ' + code); this.code = code; }
}

// StartError: the program did not start (it ran no code).
export class StartError extends Error {}

// jspiSupported: this engine has JavaScript Promise Integration.
export const jspiSupported = () =>
  typeof WebAssembly.Suspending === 'function' && typeof WebAssembly.promising === 'function';

// usesJSPI: the module is linked with the JSPI runtime.
export const usesJSPI = (mod) =>
  WebAssembly.Module.imports(mod).some((i) => i.module === 'marmot' && i.name === 'switch');

export async function runWasi(bytes, opt = {}) {
  const args = opt.args || ['main.wasm'];
  const env = Object.entries(opt.env || {}).map(([k, v]) => `${k}=${v}`);
  const enc = new TextEncoder();
  const dec = [new TextDecoder(), new TextDecoder()];
  let memory;
  const view = () => new DataView(memory.buffer);
  const u8 = () => new Uint8Array(memory.buffer);
  const out = [null, opt.onStdout || (() => {}), opt.onStderr || (() => {})];
  const now = () => BigInt(Math.round(performance.now() * 1e6));
  const realNow = () => BigInt(Date.now()) * 1000000n;

  // strings: a list of NUL terminated buffers, pointers at ptrs, bytes at buf
  const putStrings = (list, ptrs, buf) => {
    const v = view(), m = u8();
    for (const s of list) {
      v.setUint32(ptrs, buf, true); ptrs += 4;
      const b = enc.encode(s + '\0'); m.set(b, buf); buf += b.length;
    }
    return ESUCCESS;
  };
  const sizes = (list, pn, pb) => {
    const v = view();
    v.setUint32(pn, list.length, true);
    v.setUint32(pb, list.reduce((n, s) => n + enc.encode(s).length + 1, 0), true);
    return ESUCCESS;
  };
  const sleepUntil = (deadline) => {
    // No timers can run inside a synchronous host call: wait in place. In a Web Worker this
    // only blocks the program's own thread.
    if (typeof SharedArrayBuffer !== 'undefined' && typeof Atomics !== 'undefined' && Atomics.wait) {
      const ms = Number(deadline - now()) / 1e6;
      if (ms > 0) {
        try { Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms); return; } catch {}
      }
    }
    while (now() < deadline) {}
  };

  const wasi = {
    args_get: (p, b) => putStrings(args, p, b),
    args_sizes_get: (pn, pb) => sizes(args, pn, pb),
    environ_get: (p, b) => putStrings(env, p, b),
    environ_sizes_get: (pn, pb) => sizes(env, pn, pb),
    clock_res_get: (id, p) => { view().setBigUint64(p, 1000n, true); return ESUCCESS; },
    clock_time_get: (id, prec, p) => { view().setBigUint64(p, id === 0 ? realNow() : now(), true); return ESUCCESS; },
    fd_write: (fd, iovs, n, pw) => {
      if (fd !== 1 && fd !== 2) return EBADF;
      const v = view(), m = u8();
      let total = 0, text = '';
      for (let i = 0; i < n; i++) {
        const ptr = v.getUint32(iovs + 8 * i, true), len = v.getUint32(iovs + 8 * i + 4, true);
        text += dec[fd - 1].decode(m.subarray(ptr, ptr + len), { stream: true });
        total += len;
      }
      if (text) out[fd](text);
      v.setUint32(pw, total, true);
      return ESUCCESS;
    },
    fd_read: (fd, iovs, n, pr) => { if (fd !== 0) return EBADF; view().setUint32(pr, 0, true); return ESUCCESS; },
    fd_close: () => ESUCCESS,
    fd_sync: () => ESUCCESS,
    fd_seek: (fd) => (fd > 2 ? EBADF : ESPIPE),
    fd_fdstat_get: (fd, p) => {
      if (fd > 2) return EBADF;
      const v = view();
      v.setUint8(p, fd === 0 ? 2 : 2); // character device
      v.setUint16(p + 2, 0, true);
      v.setBigUint64(p + 8, 0xffffffffffffffffn, true);
      v.setBigUint64(p + 16, 0xffffffffffffffffn, true);
      return ESUCCESS;
    },
    fd_fdstat_set_flags: () => ESUCCESS,
    // the file calls without a file system (memfs.js replaces them): no descriptor but 0 to 2
    fd_prestat_get: () => EBADF,
    fd_prestat_dir_name: () => EBADF,
    fd_filestat_get: (fd, p) => {
      if (fd > 2) return EBADF;
      for (let i = 0; i < 64; i += 8) view().setBigUint64(p + i, 0n, true);
      view().setUint8(p + 16, 2); // character device
      return ESUCCESS;
    },
    fd_advise: (fd) => (fd > 2 ? EBADF : ESPIPE),
    fd_allocate: (fd) => (fd > 2 ? EBADF : ENOTSUP),
    fd_datasync: (fd) => (fd > 2 ? EBADF : EINVAL),
    fd_fdstat_set_rights: (fd) => (fd > 2 ? EBADF : ESUCCESS),
    fd_filestat_set_size: (fd) => (fd > 2 ? EBADF : EINVAL),
    fd_filestat_set_times: (fd) => (fd > 2 ? EBADF : ESUCCESS),
    fd_pread: (fd) => (fd > 2 ? EBADF : ESPIPE),
    fd_pwrite: (fd) => (fd > 2 ? EBADF : ESPIPE),
    fd_readdir: (fd) => (fd > 2 ? EBADF : ENOTDIR),
    fd_renumber: (from, to) => (from > 2 || to > 2 ? EBADF : ENOTSUP),
    fd_tell: (fd) => (fd > 2 ? EBADF : ESPIPE),
    path_create_directory: () => EBADF, path_filestat_get: () => EBADF, path_filestat_set_times: () => EBADF,
    path_link: () => EBADF, path_open: () => EBADF, path_readlink: () => EBADF, path_remove_directory: () => EBADF,
    path_rename: () => EBADF, path_symlink: () => EBADF, path_unlink_file: () => EBADF,
    random_get: (p, n) => { crypto.getRandomValues(u8().subarray(p, p + n)); return ESUCCESS; },
    sched_yield: () => ESUCCESS,
    proc_exit: (code) => { throw new Exit(code); },
    proc_raise: () => ENOTSUP,
    // no sockets: no descriptor is one
    sock_accept: () => EBADF, sock_recv: () => EBADF, sock_send: () => EBADF, sock_shutdown: () => EBADF,
    // poll_oneoff: clock subscriptions sleep; anything on fds is ready at once.
    poll_oneoff: (inp, outp, nsubs, pn) => {
      const v = view();
      let deadline = null;
      for (let i = 0; i < nsubs; i++) {
        const s = inp + 48 * i;
        if (v.getUint8(s + 8) === 0) { // clock
          const t = v.getBigUint64(s + 24, true), abs = v.getUint16(s + 40, true) & 1;
          const d = abs ? t - (v.getUint32(s + 16, true) === 0 ? realNow() - now() : 0n) : now() + t;
          if (deadline === null || d < deadline) deadline = d;
        }
      }
      if (deadline !== null) sleepUntil(deadline);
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
  // Files: an in-memory file system (memfs.js), its preopened directories as fds 3, 4, ...;
  // a program given none gets an empty one (opt.fs === false: none at all)
  if (opt.fs !== false) {
    const { MemFS, wasiFiles } = await import('./memfs.js');
    let fs = opt.fs;
    if (!fs) {
      fs = new MemFS();
      fs.mkdirAll('/tmp');
    }
    Object.assign(wasi, wasiFiles(fs, opt.preopens || ['/'], { ...wasi }, () => memory));
  }
  const imports = { wasi_snapshot_preview1: new Proxy(wasi, {
    get: (t, k) => t[k] || (() => ENOSYS), // not a call of WASI preview 1
  }) };
  // bytes: the module's bytes, or a compiled WebAssembly.Module (compile once, run often)
  const mod = bytes instanceof WebAssembly.Module ? bytes : await WebAssembly.compile(bytes);
  if (usesJSPI(mod)) return runJSPI(mod, imports, (m) => (memory = m));
  const instance = await WebAssembly.instantiate(mod, imports);
  memory = instance.exports.memory;
  try {
    instance.exports._start();
    return 0;
  } catch (e) {
    if (e instanceof Exit) return e.code;
    throw e;
  }
}

// runJSPI: the host side of goroutine switching with JSPI (runtime/core/src/arch_wasm32.c,
// RT_WASM_JSPI; runtime/core/test/wasm/jspi.mjs is the reference host). switch(from, to,
// fresh) suspends the calling stack (from) and starts to on a new stack (fresh) or resumes
// it. proc_exit on any stack ends the run with its status; a trap on any stack rejects.
async function runJSPI(mod, imports, setMemory) {
  if (!jspiSupported()) throw new StartError('this browser has no JSPI (WebAssembly.Suspending)');
  let finish, fail;
  const done = new Promise((res, rej) => { finish = res; fail = rej; });
  const end = (e) => (e instanceof Exit ? finish(e.code) : fail(e));
  // stacks suspended in marmot.switch, by context address: the resolve of the promise
  // each one waits on
  const waiting = new Map();
  let gorun;
  const marmot = {
    switch: new WebAssembly.Suspending((from, to, fresh) => {
      const p = new Promise((r) => waiting.set(from, r));
      const r = waiting.get(to);
      waiting.delete(to);
      // a new stack starts from a microtask, on top of no wasm frames; a fresh context at
      // an exited goroutine's address drops its old stack
      if (fresh) queueMicrotask(() => gorun(to).catch(end));
      else r();
      return p;
    }),
  };
  let instance;
  try {
    instance = await WebAssembly.instantiate(mod, { ...imports, marmot });
    gorun = WebAssembly.promising(instance.exports.marmot_gorun);
  } catch (e) {
    throw new StartError(String(e?.message ?? e));
  }
  setMemory(instance.exports.memory);
  WebAssembly.promising(instance.exports._start)().then(() => finish(0), end);
  return done;
}
