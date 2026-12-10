// Run for an edited program, in the browser (or Node): the front end (marmot-play.wasm -run)
// turns the source into the program's own module, the backend (play tools) compiles it to an
// object, wasm-ld links it with the prebuilt standard library and runtime, and binaryen's
// Asyncify pass makes goroutine switches work. The result runs in run-worker.js.
// With switches: 'jspi' the build links the JSPI runtime instead and runs binaryen's
// spill-pointers pass (about 7 times faster than Asyncify, and half the size); the result
// needs an engine with JSPI (wasi.js jspiSupported). The standard library is the same.
//
//   const b = new Builder(assets, { cache, mode, fs });
//   const r = await b.build(src, { onProgress, switches, mode });  // {ok, wasm, diagnostics, error, times}
//
// assets holds loaders, each called at most once, on the first build that needs it:
//   front(): WebAssembly.Module of marmot-play.wasm   bundle(): Uint8Array of its tar (not
//   needed when fs, a MemFS with the tar loaded, is given)
//   tools(): the createTools factory of play-tools.mjs   toolsModule(): its WebAssembly.Module
//   std(mode), rt(), rtBitcode(): Uint8Array of std-<mode>.a, librtcore.a, rtcore.bc
//   modes (optional): the modes std has (default ['dev'])
//   rtJSPI(), rtBitcodeJSPI(): the same for the JSPI runtime (only for switches: 'jspi')
//   binaryen(): the binaryen.js module
//   prefetch(name) (optional): download an asset without evaluating it (into the HTTP cache)
//   version: a string that changes with any asset (part of the cache key)
//   web(mode) (optional): Uint8Array of web-<mode>.a, the standard library and the host packages
//   built for -target web (target: 'web'), webModes: the modes it has
//   pack(name, mode) (optional): Uint8Array of pack-<name>-<mode>.a, the standard library and
//   the modules of a dependency pack (pack: name; its files must be in fs already)
//   std(mode, 'simd'), web(mode, 'simd'), pack(name, mode, 'simd') (optional): the same
//   archives built with MARMOT_WASM_SIMD=1 (stdobj -simd: std-<mode>-simd.a and so on), for
//   build(src, { simd: true }); simdModes and webSimdModes: the modes they exist for
// cache (optional): {get(key) -> Uint8Array|undefined, put(key, bytes)}, see browserCache.
import { runWasi } from './wasi.js';
import { MemFS } from './memfs.js';

// The backend arguments of the driver for a wasip1/wasm build (marmot build -target
// wasip1/wasm -x), minus the batch, job and cache options: the same as for the prebuilt std
// of the mode. A dev build goes through the tier0 code generator, an -O 2 build does not
// (driver: build.tier0).
const commonArgs = ['-O', '2', '--emit=obj', '--rt-bitcode=/rtcore.bc', '--target=wasip1/wasm',
  '-fast-isel=false', '-split-large=20000'];
// SIMD_ARG: the backend argument of MARMOT_WASM_SIMD=1 (internal/wasmfile SIMDBackendArg). A
// simd build's own object and its archives both have it: the program then uses v128
// instructions, and an engine without SIMD rejects the whole module (simdSupported).
export const SIMD_ARG = '-mattr=+simd128';
export const backendArgsFor = (mode, simd = false) =>
  [...commonArgs, ...(simd ? [SIMD_ARG] : []), ...(mode === 'dev' ? ['-tier0'] : []), '-keep-call-sites'];
export const backendArgs = backendArgsFor('dev');
// the modes the page can build: -release optimizes the whole program at once, and the page
// links the program's own package with a prebuilt standard library
export const buildModes = ['dev', 'O2'];

// FEATURES: the lines of the custom section marmot.features (internal/wasmfile FeaturesSection),
// as internal/driver/wasm.go cleanWasm writes them: "netpoll", runtime/core/src/netpoll.c.
export const FEATURES = ['netpoll'];

// withFeatures: bytes with a custom section marmot.features of these lines appended (wasm-ld
// and binaryen write none: the driver adds it after its link too)
export function withFeatures(bytes, features) {
  const name = 'marmot.features';
  const enc = new TextEncoder();
  const leb = (n) => { const o = []; do { let b = n & 0x7f; n >>>= 7; if (n) b |= 0x80; o.push(b); } while (n); return o; };
  const nm = enc.encode(name), body = enc.encode(features.map((f) => f + '\n').join(''));
  const payload = [...leb(nm.length), ...nm, ...body];
  const sec = new Uint8Array([0, ...leb(payload.length), ...payload]);
  const out = new Uint8Array(bytes.length + sec.length);
  out.set(bytes, 0);
  out.set(sec, bytes.length);
  return out;
}

// rodataBounds: writes the bounds of .rodata into the runtime's layout record in a linked
// module, in place, as the driver does after its link (internal/wasmfile RodataBounds): the
// record is the data segment marmot_wasmlayout (runtime/core/src/os_wasi.c rt_wasmlayout),
// the tag "marmotRO", then start and end as little-endian 32-bit words. Without them the
// collector scans constant data for heap addresses. Both segments are found by their names
// (subsection 9 of the name section); a module without them is left as it is (the runtime then
// scans .rodata). Returns whether it wrote the record. Before binaryen: its passes may split
// data segments and drop their names.
export function rodataBounds(bytes) {
  let p = 8;
  const leb = (signed) => {
    let r = 0, m = 1, b;
    do { b = bytes[p++]; r += (b & 0x7f) * m; m *= 128; } while (b & 0x80 && p < bytes.length);
    return signed && b & 0x40 ? r - m : r;
  };
  const str = () => { const n = leb(); const s = new TextDecoder().decode(bytes.subarray(p, p + n)); p += n; return s; };
  let data = -1;
  const names = new Map();
  while (p < bytes.length) {
    const id = bytes[p++], end = leb() + p;
    if (id === 11) data = p;
    else if (id === 0 && str() === 'name') {
      while (p < end) {
        const sub = bytes[p++], subEnd = leb() + p;
        if (sub === 9) for (let k = leb(); k > 0; k--) { const i = leb(); names.set(i, str()); }
        p = subEnd;
      }
    }
    p = end;
  }
  if (data < 0) return false;
  p = data;
  const segs = [];
  for (let k = leb(); k > 0; k--) {
    const flags = leb();
    if (flags === 2) leb();
    let addr = -1;
    if (flags !== 1) {
      if (bytes[p++] !== 0x41) return false;
      addr = leb(true);
      if (bytes[p++] !== 0x0b) return false;
    }
    const size = leb();
    segs.push({ start: p, end: p + size, addr });
    p += size;
  }
  let ro, rec;
  segs.forEach((s, i) => { const n = names.get(i); if (n === '.rodata') ro = s; else if (n === 'marmot_wasmlayout') rec = s; });
  if (!ro || !rec || ro.addr < 0 || rec.addr < 0 || rec.end - rec.start < 16) return false;
  if (new TextDecoder().decode(bytes.subarray(rec.start, rec.start + 8)) !== 'marmotRO') return false;
  const v = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  v.setUint32(rec.start + 8, ro.addr, true);
  v.setUint32(rec.start + 12, ro.addr + (ro.end - ro.start), true);
  return true;
}

export class Builder {
  constructor(assets, { cache, mode = 'dev', fs } = {}) {
    this.assets = assets;
    this.cache = cache;
    this.mode = mode;
    this.fs = fs;
    this.memo = new Map();
  }

  // load: an asset, loaded once; 'std:MODE' is std of that mode.
  load(name) {
    const [base, ...args] = name.split(':');
    if (!this.memo.has(name)) this.memo.set(name, Promise.resolve().then(() => this.assets[base](...args)));
    return this.memo.get(name);
  }

  // modes: the modes this builder's assets can build (with simd: those with simd archives)
  modes(target, simd = false) {
    const a = this.assets;
    const have = simd ? (target === 'web' ? a.webSimdModes : a.simdModes) ?? []
      : target === 'web' ? a.webModes ?? [] : a.modes ?? ['dev'];
    return have.filter((m) => buildModes.includes(m));
  }

  // lang 'mgo': src is in marmot's Go superset; the front end lowers it (marmot-play -lang mgo)
  // target 'web': a program for a web page (marmot build -target web): a reactor linked with
  // web-<mode>.a, always with Asyncify (app.mjs runs it); the result is app.wasm.
  // gomod and pack: a program with modules, its go.mod and the dependency pack that has them
  // simd: the program's object and the archives use v128 instructions (MARMOT_WASM_SIMD=1);
  // check simdSupported() first
  async build(src, { onProgress = () => {}, switches = 'asyncify', mode = this.mode, lang, target, gomod, pack, simd = false } = {}) {
    const web = target === 'web';
    if (web) switches = 'asyncify';
    const jspi = switches === 'jspi';
    if (!this.modes(target, simd).includes(mode)) return { ok: false, diagnostics: [], error: 'the page cannot build in mode ' + mode + (simd ? ' with simd' : ''), times: {} };
    const lib = (pack ? `pack:${pack}:${mode}` : (web ? 'web:' : 'std:') + mode) + (simd ? ':simd' : '');
    const times = {};
    const step = async (stage, fn) => {
      onProgress({ stage });
      const t0 = performance.now();
      try { return await fn(); } finally { times[stage] = Math.round(performance.now() - t0); }
    };
    const key = await sha256(this.assets.version + '\0' + mode + '\0' + switches + '\0' + (lang || 'go') + (web ? '\0web' : '') + (pack ? '\0' + pack + '\0' + gomod : '') + (simd ? '\0simd' : '') + '\0' + FEATURES.join(',') + '\0' + src);
    if (this.cache) {
      const hit = await this.cache.get(key);
      if (hit) return { ok: true, wasm: hit, diagnostics: [], times, cached: true };
    }
    const front = await step('compile', () => this.front(src, mode, lang, target, gomod));
    if (!front.ok || !front.runMlir) return { ok: false, diagnostics: front.diagnostics || [], error: front.error, times };
    // the link and switch steps' assets load while the backend runs (binaryen.js is 13 MB).
    // Not earlier: Firefox stalled with every asset loading at once beside the front end.
    // binaryen.js is only downloaded here (assets.prefetch): evaluating it beside a start of
    // the play tools stalled the worker in Chrome and in Firefox.
    for (const a of [lib, jspi ? 'rtJSPI' : 'rt']) this.load(a).catch(() => {});
    this.assets.prefetch?.('binaryen')?.catch(() => {});
    const obj = await step('codegen', async () => {
      const r = await this.tool([...backendArgsFor(mode, simd), '-o', '/u.o', '/u.mlir'],
        { '/u.mlir': front.runMlir, '/rtcore.bc': await this.load(jspi ? 'rtBitcodeJSPI' : 'rtBitcode') }, '/u.o');
      return r;
    });
    if (!obj.out) return { ok: false, diagnostics: [], error: 'codegen failed (exit ' + obj.code + '):\n' + obj.err, times };
    // a reactor (internal/driver/wasm.go linkWasm): _initialize in place of _start
    const entry = web ? ['--no-entry', '--export=_initialize'] : jspi ? ['--export=marmot_gorun'] : [];
    const linked = await step('link', async () => this.tool(['wasm-ld', '-o', '/p.wasm', ...entry, '/u.o', '/std.a', '/rt.a'],
      { '/u.o': obj.out, '/std.a': await this.load(lib), '/rt.a': await this.load(jspi ? 'rtJSPI' : 'rt') }, '/p.wasm'));
    if (!linked.out) return { ok: false, diagnostics: [], error: 'link failed (exit ' + linked.code + '):\n' + linked.err, times };
    rodataBounds(linked.out);
    const switched = jspi
      ? await step('spill', async () => spillPointers(await this.load('binaryen'), linked.out))
      : await step('asyncify', async () => asyncify(await this.load('binaryen'), linked.out, web));
    // the section the driver writes after its link (cleanWasm): hosts read it to know that stdin
    // can be nonblocking (the page's terminal: without it a read of stdin waits for a key and
    // stops every goroutine, so a program that reads keys beside its output never draws)
    const wasm = withFeatures(switched, FEATURES);
    if (this.cache) await this.cache.put(key, wasm);
    return { ok: true, wasm, diagnostics: front.diagnostics || [], times };
  }

  // preload: start loading everything a build with these switches needs (the page calls it
  // when the user starts editing, so a Run waits for none of it). Errors show at the build.
  preload(switches = 'asyncify', mode = this.mode, target, simd = false) {
    const web = target === 'web';
    const jspi = switches === 'jspi' && !web;
    // a mode without simd archives preloads the plain ones; build() with simd fails for it
    // instead, so a page asks modes(target, true) before it sets simd
    simd = simd && this.modes(target, true).includes(mode);
    const lib = (web ? 'web:' : 'std:') + (this.modes(target, simd).includes(mode) ? mode : 'dev') + (simd ? ':simd' : '');
    for (const a of ['toolsModule', 'tools', lib, jspi ? 'rtJSPI' : 'rt', jspi ? 'rtBitcodeJSPI' : 'rtBitcode', 'binaryen'])
      this.load(a).catch(() => this.memo.delete(a));
  }

  // front: marmot-play -run on the source; the parsed reply.
  async front(src, mode = this.mode, lang, target, gomod) {
    if (!this.fs) {
      const [bundle] = await Promise.all([this.load('bundle'), this.load('front')]);
      this.fs = new MemFS();
      this.fs.loadTar(bundle, '/');
    }
    this.fs.writeFile('/play/main.go', src);
    if (gomod) this.fs.writeFile('/play/go.mod', gomod);
    let out = '', err = '';
    const code = await runWasi(await this.load('front'), {
      fs: this.fs, preopens: ['/'],
      args: ['marmot-play', '-mode', mode, '-run', ...(lang === 'mgo' ? ['-lang', 'mgo'] : []), ...(target === 'web' ? ['-target', 'web'] : []), ...(gomod ? ['-mod', '/play/go.mod'] : []), '/play/main.go'],
      env: { HOME: '/tmp', PWD: '/play', TMPDIR: '/tmp', MARMOT_ROOT: '/root', MARMOT_MERGED_GOROOT: '/goroot' },
      onStdout: (t) => (out += t), onStderr: (t) => (err += t),
    });
    try {
      return JSON.parse(out);
    } catch {
      return { ok: false, error: 'the compiler stopped (exit ' + code + '):\n' + err.slice(-2000) };
    }
  }

  // tool: one run of play tools (a fresh instance: the runtime exits after main) with the
  // given files; the output file, the exit code and the end of stderr. When the instance
  // does not start (instantiate fails, for example when the browser has no memory left for
  // it), the code is -1: Emscripten's createTools never settles after a failed
  // instantiateWasm, so the failure is raced against it (the build waited forever before).
  async tool(args, files, output) {
    const [createTools, mod] = await Promise.all([this.load('tools'), this.load('toolsModule')]);
    let err = '';
    let failed;
    const failure = new Promise((_, reject) => (failed = reject));
    let t;
    try {
      t = await Promise.race([
        createTools({
          instantiateWasm: (imports, ok) => { WebAssembly.instantiate(mod, imports).then((i) => ok(i, mod), failed); return {}; },
          print: () => {}, printErr: (s) => (err += s + '\n'),
        }),
        failure,
      ]);
    } catch (e) {
      return { code: -1, err: 'the build tools did not start: ' + String(e?.message ?? e) + '\nClose other tabs, then run again.', out: null };
    }
    for (const [p, d] of Object.entries(files)) t.FS.writeFile(p, d);
    let code = 0;
    try { code = t.callMain(args); } catch (e) { code = e && e.status !== undefined ? e.status : String(e); }
    let out = null;
    if (code === 0) try { out = t.FS.readFile(output); } catch {}
    return { code, err: err.slice(-4000), out };
  }
}

// simdSupported: whether this engine runs v128 code (a build with simd: true). A module with
// one v128.const function validates only where WebAssembly SIMD is on.
export const simdSupported = () => WebAssembly.validate(new Uint8Array([0, 97, 115, 109, 1, 0, 0, 0,
  1, 5, 1, 96, 0, 1, 123, 3, 2, 1, 0, 10, 22, 1, 20, 0, 253, 12, ...new Array(16).fill(0), 11]));

// asyncify: the runtime's Asyncify pass (internal/driver/wasm.go asyncifyFlags), no optimization.
// exports: the host enters the program through exports (a reactor): ctx_run_host stays out of
// the rewrite too (asyncifyFlagsFor). rt_stack_overflow, the call of every stack limit check,
// stays out when the program has it (asyncifyRemove).
export function asyncify(binaryen, bytes, exports = false) {
  const m = binaryen.readBinary(bytes);
  try {
    binaryen.setPassArgument('asyncify-imports', 'asyncify.start_unwind');
    const remove = exports ? ['ctx_run', 'ctx_run_host'] : ['ctx_run'];
    if (m.getFunction('rt_stack_overflow')) remove.push('rt_stack_overflow');
    binaryen.setPassArgument('asyncify-removelist', remove.join(','));
    binaryen.setOptimizeLevel(0);
    // names stay (as wasm-opt -g in the driver): stack traces of traps name the functions
    binaryen.setDebugInfo(true);
    m.runPasses(['asyncify']);
    return m.emitBinary();
  } finally {
    m.dispose();
  }
}

// spillPointers: the JSPI runtime's pass (runtime/core Makefile JSPI_FLAGS): every pointer
// live across a call is stored to the shadow stack, where the collector scans it (the
// locals of a suspended engine stack are out of its reach). No optimization.
export function spillPointers(binaryen, bytes) {
  const m = binaryen.readBinary(bytes);
  try {
    binaryen.setOptimizeLevel(0);
    binaryen.setDebugInfo(true);
    m.runPasses(['spill-pointers']);
    return m.emitBinary();
  } finally {
    m.dispose();
  }
}

// browserCache: a cache of built programs in the Cache API, by content hash.
export function browserCache(name = 'marmot-play-run') {
  const url = (key) => new URL('/__run/' + key, self.location.origin).href;
  return {
    async get(key) {
      const r = await (await caches.open(name)).match(url(key));
      return r ? new Uint8Array(await r.arrayBuffer()) : undefined;
    },
    async put(key, bytes) {
      await (await caches.open(name)).put(url(key), new Response(bytes, { headers: { 'content-type': 'application/wasm' } }));
    },
  };
}

async function sha256(s) {
  const d = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(s));
  return [...new Uint8Array(d)].map((b) => b.toString(16).padStart(2, '0')).join('');
}
