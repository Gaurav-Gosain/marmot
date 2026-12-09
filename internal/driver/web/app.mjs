// app.mjs: the JavaScript side of a Go program built with
// marmot build -target web. Written by marmot next to app.wasm and
// index.html.
//
// run() instantiates app.wasm, runs the package initializers
// (_initialize), and starts main in a goroutine (marmot_web_start). Every
// export returns when no goroutine can run, with the time to Go's next
// timer in nanoseconds (-1: none), and a timeout calls marmot_host_tick
// then. Calls that wait for a promise (requestAdapter, mapAsync) return a
// handle; when the promise settles, the result is kept under the handle
// and Go is called with marmot_host_complete (internal/hostcall).
//
// WebGPU objects live in objs; Go holds their indexes (web/wgpu). Data
// goes from Go's memory to the browser as a view of the wasm memory at the
// Go pointer, so there is no copy here. The memory's buffer changes when
// the memory grows, so no view is kept across a call into Go.

// marmot:imports
const enc = new TextEncoder();
const dec = new TextDecoder();

let ex = null; // the instance's exports
let exited = false;
const results = new Map(); // handle -> { status, bytes }
let nextHandle = 1;
let timer = null;
let timerAt = Infinity;

const u8 = () => new Uint8Array(ex.memory.buffer);
const view = () => new DataView(ex.memory.buffer);
const str = (p, n) => dec.decode(u8().subarray(p, p + n));

// copyOut copies b to Go's buffer (p, n) and returns b's length: Go calls
// again with a larger buffer when it did not fit.
function copyOut(b, p, n) {
  if (b.length <= n) u8().set(b, p);
  return b.length;
}

// Frame statistics: the time Go spends in each frame (marmot_web_frame),
// for tests and benchmarks.
export const stats = { frames: 0, frameMs: [] };

// ---- WASI preview 1, as far as Go needs it in a page ----

class Exit extends Error {
  constructor(code) {
    super("exit " + code);
    this.code = code;
  }
}

const ESUCCESS = 0, EBADF = 8, ENOSYS = 52;
const lines = ["", "", ""];
let onOutput = null; // run's output option
let terminal = false; // run's terminal option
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
    // The console takes whole lines.
    let k;
    while ((k = lines[fd].indexOf("\n")) >= 0) {
      const line = lines[fd].slice(0, k);
      lines[fd] = lines[fd].slice(k + 1);
      if (onOutput) onOutput(fd, line);
      else (fd === 1 ? console.log : console.error)(line);
    }
    v.setUint32(pw, total, true);
    return ESUCCESS;
  },
  fd_read: () => EBADF,
  fd_close: () => ESUCCESS,
  fd_seek: () => ESUCCESS,
  fd_sync: () => ESUCCESS,
  // fds 0 to 2 are character devices (2), which the runtime takes for a
  // terminal, only when run's terminal option says the output goes to one.
  // Otherwise their type is unknown (0), and a panic report is plain text.
  fd_fdstat_get(fd, p) {
    if (fd > 2) return EBADF;
    const v = view();
    v.setUint8(p, terminal ? 2 : 0);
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
    for (let i = 0; i < n; i += 65536) crypto.getRandomValues(b.subarray(i, Math.min(n, i + 65536)));
    return ESUCCESS;
  },
  sched_yield: () => ESUCCESS,
  proc_exit(code) {
    throw new Exit(code);
  },
  // A sleep outside the idle loop: report every subscription ready at once.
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

// ---- calls into Go ----

let exitResolve = null;
const exitCode = new Promise((r) => (exitResolve = r));

// enter calls an export and handles what it returns: the time to Go's
// next timer, or the end of the program.
function enter(f, ...args) {
  if (exited) return;
  let ns;
  try {
    ns = f(...args);
  } catch (e) {
    exited = true;
    endInput();
    if (timer !== null) clearTimeout(timer);
    if (e instanceof Exit) {
      exitResolve(e.code);
      return;
    }
    exitResolve(2);
    throw e;
  }
  after(ns);
}

function after(ns) {
  ns = Number(ns);
  if (!(ns >= 0)) return; // -1: no timer; undefined: _initialize
  const at = performance.now() + ns / 1e6;
  if (timer !== null && timerAt <= at) return;
  if (timer !== null) clearTimeout(timer);
  timerAt = at;
  timer = setTimeout(() => {
    timer = null;
    timerAt = Infinity;
    enter(ex.marmot_host_tick);
  }, Math.max(0, ns / 1e6));
}

// track keeps the result of promise p under a new handle and calls Go when
// it settles. p resolves to { status, bytes }.
function track(p) {
  const h = nextHandle++;
  p.then(
    (r) => results.set(h, r),
    (e) => results.set(h, { status: 2, bytes: enc.encode(String(e && e.message ? e.message : e)) }),
  ).then(() => enter(ex.marmot_host_complete, h));
  return h;
}

const none = { status: 1, bytes: new Uint8Array() };
const done = () => ({ status: 0, bytes: new Uint8Array() });

// The results of host calls that waited for a promise (internal/hostcall).
const marmot_host = {
  result_status: (h) => results.get(h).status,
  result_read: (h, p, n) => copyOut(results.get(h).bytes, p, n),
  result_drop: (h) => results.delete(h),
};

// ---- the page ----

// The canvas that options.canvas gives (an element or a selector): it
// replaces the one that the selector "canvas" finds, the default of
// web.CanvasSize, wgpu surfaces and webgl.GetContext.
let pageCanvas = null;
function findCanvas(sel) {
  if (sel === "canvas" && pageCanvas) return typeof pageCanvas === "string" ? document.querySelector(pageCanvas) : pageCanvas;
  return globalThis.document ? document.querySelector(sel) : null;
}

// ---- input (web.Events) ----

// The events of the program's canvas wait here until Go takes them
// (poll_events). The listeners attach at Go's first poll, so a page whose
// program never asks for input keeps the browser's own behavior.
const events = [];
let input = null; // { canvas, off }: the canvas listened to and how to stop
const MAX_EVENTS = 4096;
const KINDS = { pointerdown: 1, pointermove: 2, pointerup: 3, pointercancel: 4, wheel: 5, keydown: 6, keyup: 7 };
const PTYPES = { mouse: 0, touch: 1, pen: 2 };
let lastX = 0, lastY = 0;

// endInput removes the listeners and forgets the events, so that the next run starts clean
function endInput() {
  if (input) input.off();
  input = null;
  events.length = 0;
}

function listen(c) {
  const dpr = () => globalThis.devicePixelRatio || 1;
  const at = (e) => {
    // the content box, as web.CanvasSize measures it: inside the border
    const r = c.getBoundingClientRect();
    lastX = (e.clientX - r.left - c.clientLeft) * dpr();
    lastY = (e.clientY - r.top - c.clientTop) * dpr();
  };
  const mods = (e) => (e.shiftKey ? 1 : 0) | (e.ctrlKey ? 2 : 0) | (e.altKey ? 4 : 0) | (e.metaKey ? 8 : 0) | (e.repeat ? 16 : 0);
  const push = (ev) => {
    if (ev.kind === 2) {
      // a move replaces the move of the same pointer that Go has not taken yet, unless a
      // down, up or cancel of that pointer came after it
      for (let i = events.length - 1; i >= 0; i--) {
        const q = events[i];
        if (q.id !== ev.id || q.kind > 4) continue;
        if (q.kind === 2) {
          events.splice(i, 1);
          events.push(ev);
          return;
        }
        break;
      }
    }
    if (events.length >= MAX_EVENTS) {
      // full: a move or wheel is dropped; a down or key down takes the place of the oldest
      // move or wheel, or is dropped when there is none. An up, cancel or key up always goes
      // in, so Go sees every button and key that went down go up.
      if (ev.kind === 2 || ev.kind === 5) return;
      const up = ev.kind === 3 || ev.kind === 4 || ev.kind === 7;
      const i = events.findIndex((q) => q.kind === 2 || q.kind === 5);
      if (i >= 0) events.splice(i, 1);
      else if (!up) return;
    }
    events.push(ev);
  };
  const pointer = (e) => {
    at(e);
    if (e.type === "pointerdown") {
      c.focus({ preventScroll: true });
      try { c.setPointerCapture(e.pointerId); } catch {}
    }
    push({ kind: KINDS[e.type], button: e.type === "pointerdown" || e.type === "pointerup" ? e.button : -1, buttons: e.buttons,
      mods: mods(e), ptype: PTYPES[e.pointerType] ?? 0, id: e.pointerId, x: lastX, y: lastY, dx: 0, dy: 0, key: "", code: "" });
  };
  const wheel = (e) => {
    e.preventDefault();
    at(e);
    // lines and pages in pixels, as browsers scroll them
    const k = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? c.clientHeight || 400 : 1;
    push({ kind: 5, button: -1, buttons: e.buttons, mods: mods(e), ptype: 0, id: 1, x: lastX, y: lastY, dx: e.deltaX * k, dy: e.deltaY * k, key: "", code: "" });
  };
  const key = (e) => {
    // Tab moves the focus on, and the browser's shortcuts stay the browser's
    if (e.key !== "Tab" && !e.ctrlKey && !e.metaKey) e.preventDefault();
    push({ kind: KINDS[e.type], button: -1, buttons: 0, mods: mods(e), ptype: 0, id: 0, x: lastX, y: lastY, dx: 0, dy: 0, key: e.key, code: e.code });
  };
  const menu = (e) => e.preventDefault(); // the right button is the program's
  const on = [["pointerdown", pointer], ["pointermove", pointer], ["pointerup", pointer], ["pointercancel", pointer],
    ["wheel", wheel, { passive: false }], ["keydown", key], ["keyup", key], ["contextmenu", menu]];
  for (const [t, f, o] of on) c.addEventListener(t, f, o);
  const tabIndex = c.getAttribute("tabindex"), touchAction = c.style.touchAction;
  if (tabIndex === null) c.tabIndex = 0;
  c.style.touchAction = "none";
  return () => {
    for (const [t, f, o] of on) c.removeEventListener(t, f, o);
    if (tabIndex === null) c.removeAttribute("tabindex");
    c.style.touchAction = touchAction;
  };
}

// utf8Prefix encodes s and cuts it to at most n bytes at a code point boundary
function utf8Prefix(s, n) {
  const b = enc.encode(s);
  if (b.length <= n) return b;
  let k = n;
  while (k > 0 && (b[k] & 0xc0) === 0x80) k--;
  return b.subarray(0, k);
}

// putEvent writes ev at p in the layout of web/web_wasip1.go rawEvent (96
// bytes)
function putEvent(p, ev) {
  const v = view();
  v.setUint8(p, ev.kind);
  v.setInt8(p + 1, ev.button);
  v.setUint8(p + 2, ev.buttons);
  v.setUint8(p + 3, ev.mods);
  v.setUint8(p + 4, ev.ptype);
  const key = utf8Prefix(ev.key, 24), code = utf8Prefix(ev.code, 24);
  v.setUint8(p + 5, key.length);
  v.setUint8(p + 6, code.length);
  v.setInt32(p + 8, ev.id, true);
  v.setFloat64(p + 16, ev.x, true);
  v.setFloat64(p + 24, ev.y, true);
  v.setFloat64(p + 32, ev.dx, true);
  v.setFloat64(p + 40, ev.dy, true);
  u8().set(key, p + 48);
  u8().set(code, p + 72);
}

let framePending = false;
let afterFrame = null; // run's afterFrame option
const web = {
  request_frame() {
    if (framePending) return;
    framePending = true;
    requestAnimationFrame((t) => {
      framePending = false;
      const t0 = performance.now();
      if (exited) return;
      enter(ex.marmot_web_frame, t);
      stats.frames++;
      if (afterFrame) afterFrame(t);
      if (stats.frameMs.length < 100000) stats.frameMs.push(performance.now() - t0);
    });
  },
  poll_events(p, n) {
    if (!input) {
      const c = findCanvas("canvas");
      if (!c) return 0;
      input = { canvas: c, off: listen(c) };
    }
    const k = Math.min(n, events.length);
    for (let i = 0; i < k; i++) putEvent(p + 96 * i, events[i]);
    events.splice(0, k);
    return k;
  },
  canvas_size(sp, sn, wh, fit) {
    const c = findCanvas(str(sp, sn));
    if (!c) return 0;
    const dpr = globalThis.devicePixelRatio || 1;
    const w = Math.max(1, Math.round(c.clientWidth * dpr));
    const h = Math.max(1, Math.round(c.clientHeight * dpr));
    if (fit && (c.width !== w || c.height !== h)) {
      c.width = w;
      c.height = h;
    }
    const v = view();
    v.setUint32(wh, w, true);
    v.setUint32(wh + 4, h, true);
    return 1;
  },
};

// ---- WebGPU (web/wgpu) ----

const objs = [null];
const freeSlots = [];
const pinned = new Set(); // slots that Release does not free (current textures)
function put(o) {
  if (o == null) return 0;
  const h = freeSlots.length ? freeSlots.pop() : objs.length;
  objs[h] = o;
  return h;
}
const u32bytes = (x) => {
  const b = new Uint8Array(4);
  new DataView(b.buffer).setUint32(0, x, true);
  return b;
};
// trackObject: a promise of an object, kept as a handle for Go.
const trackObject = (p) => track(p.then((o) => (o == null ? none : { status: 0, bytes: u32bytes(put(o)) })));
// u64: a Go uint64 (a BigInt, negative from 2^63 up); WholeSize is undefined.
const u64 = (x) => (x === -1n ? undefined : Number(BigInt.asUintN(64, x)));
const label = (p, n) => (n > 0 ? str(p, n) : undefined);

// Generated from web/wgpu/enums.go: the WebGPU strings of the Go enum values.
const E = {
  TextureFormat: {1:"r8unorm",2:"r8snorm",3:"r8uint",4:"r8sint",5:"r16uint",6:"r16sint",7:"r16float",8:"rg8unorm",9:"rg8snorm",10:"rg8uint",11:"rg8sint",12:"r32float",13:"r32uint",14:"r32sint",15:"rg16uint",16:"rg16sint",17:"rg16float",18:"rgba8unorm",19:"rgba8unorm-srgb",20:"rgba8snorm",21:"rgba8uint",22:"rgba8sint",23:"bgra8unorm",24:"bgra8unorm-srgb",25:"rgb10a2uint",26:"rgb10a2unorm",27:"rg11b10ufloat",28:"rgb9e5ufloat",29:"rg32float",30:"rg32uint",31:"rg32sint",32:"rgba16uint",33:"rgba16sint",34:"rgba16float",35:"rgba32float",36:"rgba32uint",37:"rgba32sint",38:"stencil8",39:"depth16unorm",40:"depth24plus",41:"depth24plus-stencil8",42:"depth32float",43:"depth32float-stencil8",44:"bc1rgba-unorm",45:"bc1rgba-unorm-srgb",46:"bc2rgba-unorm",47:"bc2rgba-unorm-srgb",48:"bc3rgba-unorm",49:"bc3rgba-unorm-srgb",50:"bc4r-unorm",51:"bc4r-snorm",52:"bc5rg-unorm",53:"bc5rg-snorm",54:"bc6hrgb-ufloat",55:"bc6hrgb-float",56:"bc7rgba-unorm",57:"bc7rgba-unorm-srgb",58:"etc2rgb8unorm",59:"etc2rgb8unorm-srgb",60:"etc2rgb8a1unorm",61:"etc2rgb8a1unorm-srgb",62:"etc2rgba8unorm",63:"etc2rgba8unorm-srgb",64:"eacr11unorm",65:"eacr11snorm",66:"eacrg11unorm",67:"eacrg11snorm",68:"astc4x4unorm",69:"astc4x4unorm-srgb",70:"astc5x4unorm",71:"astc5x4unorm-srgb",72:"astc5x5unorm",73:"astc5x5unorm-srgb",74:"astc6x5unorm",75:"astc6x5unorm-srgb",76:"astc6x6unorm",77:"astc6x6unorm-srgb",78:"astc8x5unorm",79:"astc8x5unorm-srgb",80:"astc8x6unorm",81:"astc8x6unorm-srgb",82:"astc8x8unorm",83:"astc8x8unorm-srgb",84:"astc10x5unorm",85:"astc10x5unorm-srgb",86:"astc10x6unorm",87:"astc10x6unorm-srgb",88:"astc10x8unorm",89:"astc10x8unorm-srgb",90:"astc10x10unorm",91:"astc10x10unorm-srgb",92:"astc12x10unorm",93:"astc12x10unorm-srgb",94:"astc12x12unorm",95:"astc12x12unorm-srgb"},
  VertexFormat: {1:"uint8x2",2:"uint8x4",3:"sint8x2",4:"sint8x4",5:"unorm8x2",6:"unorm8x4",7:"snorm8x2",8:"snorm8x4",9:"uint16x2",10:"uint16x4",11:"sint16x2",12:"sint16x4",13:"unorm16x2",14:"unorm16x4",15:"snorm16x2",16:"snorm16x4",17:"float16x2",18:"float16x4",19:"float32",20:"float32x2",21:"float32x3",22:"float32x4",23:"uint32",24:"uint32x2",25:"uint32x3",26:"uint32x4",27:"sint32",28:"sint32x2",29:"sint32x3",30:"sint32x4"},
  BufferBindingType: {1:"uniform",2:"storage",3:"read-only-storage"},
  PrimitiveTopology: {0:"point-list",1:"line-list",2:"line-strip",3:"triangle-list",4:"triangle-strip"},
  FrontFace: {0:"ccw",1:"cw"},
  CullMode: {0:"none",1:"front",2:"back"},
  IndexFormat: {1:"uint16",2:"uint32"},
  VertexStepMode: {0:"vertex",1:"instance",2:"vertex-buffer-not-used"},
  LoadOp: {1:"clear",2:"load"},
  StoreOp: {1:"store",2:"discard"},
  PowerPreference: {1:"low-power",2:"high-performance"},
  CompositeAlphaMode: {0:"auto",1:"opaque",2:"premultiplied",3:"unpremultiplied",4:"inherit"},
  BlendOperation: {0:"add",1:"subtract",2:"reverse-subtract",3:"min",4:"max"},
  BlendFactor: {0:"zero",1:"one",2:"src",3:"one-minus-src",4:"src-alpha",5:"one-minus-src-alpha",6:"dst",7:"one-minus-dst",8:"dst-alpha",9:"one-minus-dst-alpha",10:"src-alpha-saturated",11:"constant",12:"one-minus-constant"},
};
const en = (table, v) => table[v]; // undefined for 0 (Undefined)

// Rec reads a descriptor record that Go wrote (web/wgpu record).
class Rec {
  constructor(p, n) {
    this.v = new DataView(ex.memory.buffer, p, n);
    this.o = 0;
  }
  u32() {
    const x = this.v.getUint32(this.o, true);
    this.o += 4;
    return x;
  }
  u64() {
    const lo = this.u32(), hi = this.u32();
    return lo === 0xffffffff && hi === 0xffffffff ? undefined : hi * 4294967296 + lo;
  }
  f64() {
    const x = this.v.getFloat64(this.o, true);
    this.o += 8;
    return x;
  }
  flag() {
    return this.u32() !== 0;
  }
  str() {
    const n = this.u32();
    const s = dec.decode(new Uint8Array(this.v.buffer, this.v.byteOffset + this.o, n));
    this.o += n;
    return s;
  }
  obj() {
    const h = this.u32();
    return h === 0 ? undefined : objs[h];
  }
  list(f) {
    const n = this.u32();
    const out = [];
    for (let i = 0; i < n; i++) out.push(f());
    return out;
  }
}

const orUndef = (s) => (s === "" ? undefined : s);

// The descriptors of device_create, by kind.
const creators = {
  1(d, r) {
    const lab = orUndef(r.str());
    const entries = r.list(() => {
      const binding = r.u32(), visibility = r.u32(), type = r.u32(), hasDynamicOffset = r.flag(), minBindingSize = r.u64();
      return { binding, visibility, buffer: { type: en(E.BufferBindingType, type), hasDynamicOffset, minBindingSize } };
    });
    return d.createBindGroupLayout({ label: lab, entries });
  },
  2(d, r) {
    const lab = orUndef(r.str());
    return d.createPipelineLayout({ label: lab, bindGroupLayouts: r.list(() => r.obj()) });
  },
  3(d, r) {
    const lab = orUndef(r.str());
    const layout = r.obj();
    const entries = r.list(() => {
      const binding = r.u32(), kind = r.u32(), o = r.obj(), offset = r.u64(), size = r.u64();
      if (kind === 0) return { binding, resource: { buffer: o, offset, size } };
      return { binding, resource: o };
    });
    return d.createBindGroup({ label: lab, layout, entries });
  },
  4(d, r) {
    const lab = orUndef(r.str());
    const layout = r.obj() || "auto";
    const module = r.obj(), entryPoint = orUndef(r.str());
    return d.createComputePipeline({ label: lab, layout, compute: { module, entryPoint } });
  },
  5(d, r) {
    const lab = orUndef(r.str());
    const layout = r.obj() || "auto";
    const vertex = { module: r.obj(), entryPoint: orUndef(r.str()) };
    vertex.buffers = r.list(() => {
      const arrayStride = r.u64(), stepMode = en(E.VertexStepMode, r.u32());
      const attributes = r.list(() => {
        const format = en(E.VertexFormat, r.u32()), offset = r.u64(), shaderLocation = r.u32();
        return { format, offset, shaderLocation };
      });
      return { arrayStride, stepMode, attributes };
    });
    const topology = en(E.PrimitiveTopology, r.u32()), stripIndexFormat = en(E.IndexFormat, r.u32());
    const frontFace = en(E.FrontFace, r.u32()), cullMode = en(E.CullMode, r.u32());
    const count = r.u32(), mask = r.u32(), alphaToCoverageEnabled = r.flag();
    const desc = {
      label: lab,
      layout,
      vertex,
      primitive: { topology, stripIndexFormat, frontFace, cullMode },
      multisample: { count: count || 1, mask: mask || 0xffffffff, alphaToCoverageEnabled },
    };
    if (r.flag()) {
      const module = r.obj(), entryPoint = orUndef(r.str());
      const targets = r.list(() => {
        const t = { format: en(E.TextureFormat, r.u32()), writeMask: r.u32() };
        if (r.flag()) {
          const c = () => ({ operation: en(E.BlendOperation, r.u32()), srcFactor: en(E.BlendFactor, r.u32()), dstFactor: en(E.BlendFactor, r.u32()) });
          t.blend = { color: c(), alpha: c() };
        }
        return t;
      });
      desc.fragment = { module, entryPoint, targets };
    }
    return d.createRenderPipeline(desc);
  },
};

const formatValue = Object.fromEntries(Object.entries(E.TextureFormat).map(([k, v]) => [v, Number(k)]));
const currentTexture = new Map(); // context handle -> pinned texture slot

// Imports that run a JavaScript call report a thrown error on the console
// and return fail (0: no object; -1: a host call that did not start), so
// that Go sees an error instead of a stack unwound past its frames.
// report writes an error line where the program's standard error goes
// (run's output option, else the console).
function report(line) {
  if (onOutput) onOutput(2, line);
  else console.error(line);
}
function guard(f, fail, module = "wgpu") {
  return (...a) => {
    try {
      return f(...a);
    } catch (e) {
      report(module + ": " + (e && e.message ? e.message : e));
      return fail;
    }
  };
}
// A device reports its validation errors, which WebGPU does not throw, as
// lines on standard error: a program that draws nothing then says why.
function watchDevice(d) {
  d.addEventListener("uncapturederror", (e) => report("webgpu: " + e.error.message));
  d.lost.then((i) => i.reason !== "destroyed" && report("webgpu: device lost: " + i.message));
  return d;
}
const waits = new Set(["request_adapter", "adapter_request_device", "queue_work_done", "buffer_map_async"]);

const gpu = () => globalThis.navigator && navigator.gpu;
// requestAdapter asks again when the browser has no adapter yet: headless
// Chromium answers the first request of a page with null while its GPU
// process starts.
async function requestAdapter(opts) {
  for (let i = 0; ; i++) {
    const a = await gpu().requestAdapter(opts);
    if (a || i === 10) return a;
    await new Promise((r) => setTimeout(r, 50 * (i + 1)));
  }
}
const wgpuImports = {
  available: () => (gpu() ? 1 : 0),
  release(h) {
    if (h > 0 && !pinned.has(h) && objs[h] !== undefined) {
      objs[h] = null;
      freeSlots.push(h);
    }
  },
  request_adapter: (power, fallback) =>
    trackObject(requestAdapter({ powerPreference: en(E.PowerPreference, power), forceFallbackAdapter: !!fallback })),
  adapter_request_device: (a, lp, ln) => trackObject(objs[a].requestDevice({ label: label(lp, ln) }).then(watchDevice)),
  device_queue: (d) => put(objs[d].queue),
  device_create_buffer: (d, usage, size, mapped, lp, ln) =>
    put(objs[d].createBuffer({ usage, size: u64(size), mappedAtCreation: !!mapped, label: label(lp, ln) })),
  device_create_buffer_init(d, usage, p, n, lp, ln) {
    // WebGPU wants a mapped size that is a multiple of 4.
    const size = Math.max(4, (n + 3) & ~3);
    const b = objs[d].createBuffer({ usage, size, mappedAtCreation: true, label: label(lp, ln) });
    new Uint8Array(b.getMappedRange()).set(u8().subarray(p, p + n));
    b.unmap();
    return put(b);
  },
  device_create_shader_module: (d, cp, cn, lp, ln) => put(objs[d].createShaderModule({ code: str(cp, cn), label: label(lp, ln) })),
  device_create: (d, kind, p, n) => put(creators[kind](objs[d], new Rec(p, n))),
  device_create_command_encoder: (d, lp, ln) => put(objs[d].createCommandEncoder({ label: label(lp, ln) })),
  pipeline_get_bind_group_layout: (p, i) => put(objs[p].getBindGroupLayout(i)),
  encoder_begin_compute_pass: (e, lp, ln) => put(objs[e].beginComputePass({ label: label(lp, ln) })),
  encoder_begin_render_pass(e, p, n) {
    const r = new Rec(p, n);
    const lab = orUndef(r.str());
    const colorAttachments = r.list(() => {
      const v = r.obj(), resolveTarget = r.obj(), loadOp = en(E.LoadOp, r.u32()), storeOp = en(E.StoreOp, r.u32());
      const clearValue = { r: r.f64(), g: r.f64(), b: r.f64(), a: r.f64() };
      return { view: v, resolveTarget, loadOp, storeOp, clearValue };
    });
    return put(objs[e].beginRenderPass({ label: lab, colorAttachments }));
  },
  encoder_copy_buffer_to_buffer: (e, s, so, d, dof, size) => objs[e].copyBufferToBuffer(objs[s], u64(so), objs[d], u64(dof), u64(size)),
  encoder_finish: (e, lp, ln) => put(objs[e].finish({ label: label(lp, ln) })),
  pass_set_pipeline: (pass, p) => objs[pass].setPipeline(objs[p]),
  pass_set_bind_group(pass, i, g, p, n) {
    if (n === 0) objs[pass].setBindGroup(i, objs[g]);
    else objs[pass].setBindGroup(i, objs[g], new Uint32Array(ex.memory.buffer, p, n));
  },
  pass_dispatch: (pass, x, y, z) => objs[pass].dispatchWorkgroups(x, y, z),
  pass_draw: (pass, v, i, fv, fi) => objs[pass].draw(v, i, fv, fi),
  pass_set_vertex_buffer: (pass, slot, b, off, size) => objs[pass].setVertexBuffer(slot, objs[b], u64(off), u64(size)),
  pass_end: (pass) => objs[pass].end(),
  queue_submit(q, p, n) {
    const v = view();
    const list = [];
    for (let i = 0; i < n; i++) list.push(objs[v.getUint32(p + 4 * i, true)]);
    objs[q].submit(list);
  },
  // No copy here: writeBuffer reads the wasm memory at p.
  queue_write_buffer: (q, b, off, p, n) => objs[q].writeBuffer(objs[b], u64(off), ex.memory.buffer, p, n),
  queue_work_done: (q) => track(objs[q].onSubmittedWorkDone().then(done)),
  buffer_map_async: (b, mode, off, size) => track(objs[b].mapAsync(mode, u64(off), u64(size)).then(done)),
  buffer_read_mapped(b, off, p, n) {
    const src = new Uint8Array(objs[b].getMappedRange(u64(off), n));
    u8().set(src, p);
    return n;
  },
  buffer_unmap: (b) => objs[b].unmap(),
  buffer_destroy: (b) => objs[b].destroy(),
  canvas_context(sp, sn) {
    const c = findCanvas(str(sp, sn));
    return c ? put(c.getContext("webgpu")) : 0;
  },
  context_configure(ctx, d, format, usage, alphaMode, width, height) {
    const c = objs[ctx];
    if (width > 0 && height > 0) {
      c.canvas.width = width;
      c.canvas.height = height;
    }
    const am = en(E.CompositeAlphaMode, alphaMode);
    c.configure({
      device: objs[d],
      format: en(E.TextureFormat, format),
      usage: usage || undefined,
      alphaMode: am === "opaque" || am === "premultiplied" ? am : undefined,
    });
  },
  // The current texture of a context keeps one handle, so that a program
  // that does not release it each frame does not fill the table.
  context_current_texture(ctx) {
    const t = objs[ctx].getCurrentTexture();
    let h = currentTexture.get(ctx);
    if (h === undefined) {
      h = put(t);
      pinned.add(h);
      currentTexture.set(ctx, h);
    } else objs[h] = t;
    return h;
  },
  preferred_format: () => formatValue[gpu().getPreferredCanvasFormat()] || 0,
  texture_create_view: (t) => put(objs[t].createView()),
};
for (const k of Object.keys(wgpuImports)) if (k !== "release" && k !== "available") wgpuImports[k] = guard(wgpuImports[k], waits.has(k) ? -1 : 0);

// ---- start ----

// rt is what a generated import module (package webidl) gets: the object
// table, strings in and out, and typed views of memory.
const glTypes = {
  0x1400: Int8Array, 0x1401: Uint8Array, 0x1402: Int16Array, 0x1403: Uint16Array, 0x1404: Int32Array,
  0x1405: Uint32Array, 0x1406: Float32Array, 0x140b: Uint16Array, 0x8033: Uint16Array, 0x8034: Uint16Array,
  0x8363: Uint16Array, 0x8368: Uint32Array, 0x84fa: Uint32Array, 0x8c3b: Uint32Array, 0x8c3e: Uint32Array,
};
const rt = {
  objs,
  put,
  release: (h) => wgpuImports.release(h),
  // num(x): an any result as a number (a boolean is 0 or 1, others NaN).
  num: (x) => (typeof x === "number" ? x : typeof x === "boolean" ? +x : NaN),
  // guarded(name, m): m's functions, each of which logs a JavaScript
  // exception and returns 0 (as wgpu's do).
  guarded: (name, m) => Object.fromEntries(Object.entries(m).map(([k, f]) => [k, k === "release" ? f : guard(f, 0, name)])),
  str,
  mem: () => ex.memory.buffer,
  canvas: (sel) => findCanvas(sel),
  // view(type, p, n): n bytes at p as the typed array that WebGL type
  // names (a Uint8Array for 0 and unknown types).
  view: (type, p, n) => {
    const T = glTypes[type] || Uint8Array;
    return new T(ex.memory.buffer, p, n / T.BYTES_PER_ELEMENT);
  },
  // retString(s): a handle that Go reads with hostcall.Take (0 for null).
  retString: (s) => {
    if (s == null) return 0;
    const h = nextHandle++;
    results.set(h, { status: 0, bytes: enc.encode(s) });
    return h;
  },
};

// run starts the program. Options: url (of app.wasm), imports (more import
// modules, for tests), output(fd, line) (in place of the console), canvas
// (an element or a selector: the program's canvas, which the selector
// "canvas" finds), signal (an AbortSignal that stops the program),
// afterFrame(t) (called after each frame of Go's, while the canvas still
// holds what the frame drew), terminal (true when output goes to a
// terminal emulator: the program then sees a terminal on fds 0 to 2). It
// resolves to the instance's exports when main has started; exit resolves
// to the exit code when the program ends.
export async function run(options = {}) {
  const url = options.url || new URL("app.wasm", import.meta.url);
  onOutput = options.output || null;
  terminal = !!options.terminal;
  pageCanvas = options.canvas || null;
  afterFrame = options.afterFrame || null;
  if (options.signal) options.signal.addEventListener("abort", () => stop());
  const imports = {
    wasi_snapshot_preview1: new Proxy(wasi, { get: (t, k) => t[k] || (() => ENOSYS) }),
    marmot_host,
    web,
    wgpu: wgpuImports,
    // marmot:modules
    ...(options.imports || {}),
  };
  const { instance } = await WebAssembly.instantiateStreaming(fetch(url), imports);
  ex = instance.exports;
  if (!ex.marmot_web_start) throw new Error("app.wasm has no marmot_web_start: the program must import github.com/Gaurav-Gosain/marmot/web");
  enter(ex._initialize);
  enter(ex.marmot_web_start);
  return ex;
}

export const exit = exitCode;

// stop ends the program: Go code does not run again (frames, timers and
// promise results are ignored), and exit resolves to code (default 130).
// A module runs one program: import app.mjs again (with a new query
// string) to run another.
export function stop(code = 130) {
  if (exited) return;
  exited = true;
  endInput();
  if (timer !== null) clearTimeout(timer);
  exitResolve(code);
}
