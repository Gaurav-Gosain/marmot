// host.test.mjs: tests of lib/wasm/wasm_exec.js with no Go compiler. A small
// wasm module, encoded here by hand, re-exports JavaScript functions as
// _initialize, marmot_js_start, marmot_js_tick and marmot_js_resume, so each
// test plays the Go side: it lays out gc's ABI0 frames in memory, calls the
// marmot_js imports, and returns the time to the next timer.
//
//   node --test tests/wasm/js/host.test.mjs
import nodeTest from "node:test";
import assert from "node:assert/strict";
import { fileURLToPath, pathToFileURL } from "node:url";
import { dirname, join } from "node:path";

// Each test has 5 s: a host that loses an exit leaves run pending forever.
const test = (name, fn) => nodeTest(name, { timeout: 5000 }, fn);

const root = join(dirname(fileURLToPath(import.meta.url)), "../../..");
const written = [];
globalThis.fs = { writeSync: (fd, b) => (written.push([fd, new TextDecoder().decode(b)]), b.length) };
await import(pathToFileURL(join(root, "lib/wasm/wasm_exec.js")).href);
const Go = globalThis.Go;

// The module: four imported functions re-exported, and a memory of 2 pages.
const leb = (n) => {
  const b = [];
  do {
    let x = n & 0x7f;
    n >>>= 7;
    if (n) x |= 0x80;
    b.push(x);
  } while (n);
  return b;
};
const str = (s) => [...leb(s.length), ...new TextEncoder().encode(s)];
const vec = (items) => [...leb(items.length), ...items.flat()];
const section = (id, body) => [id, ...leb(body.length), ...body];
const exportsList = ["_initialize", "marmot_js_start", "marmot_js_tick", "marmot_js_resume"];
const bytes = new Uint8Array([
  0x00, 0x61, 0x73, 0x6d, 1, 0, 0, 0,
  ...section(1, vec([[0x60, 0, 0], [0x60, 0, 1, 0x7e]])), // () -> (), () -> i64
  ...section(2, vec(exportsList.map((n, i) => [...str("t"), ...str(n), 0x00, i === 0 ? 0 : 1]))),
  ...section(5, vec([[0x00, 2]])),
  ...section(7, vec([...exportsList.map((n, i) => [...str(n), 0x00, i]), [...str("memory"), 0x02, 0]])),
]);
const module = new WebAssembly.Module(bytes);

// start makes a Go object and an instance whose exports run the given
// functions (each gets the context), and returns run, which calls go.run.
function start(fns) {
  const go = new Go();
  const ctx = { go, calls: [] };
  const wrap = (name, f) => () => {
    ctx.calls.push(name);
    return f ? f(ctx) : -1n;
  };
  const inst = new WebAssembly.Instance(module, {
    ...go.importObject,
    t: {
      _initialize: wrap("init", fns.init && ((c) => { fns.init(c); })),
      marmot_js_start: wrap("start", fns.start),
      marmot_js_tick: wrap("tick", fns.tick),
      marmot_js_resume: wrap("resume", fns.resume),
    },
  });
  ctx.inst = inst;
  ctx.mem = () => new DataView(inst.exports.memory.buffer);
  ctx.js = (name, p) => go.importObject.marmot_js["syscall/js." + name](p);
  ctx.wasi = go.importObject.wasi_snapshot_preview1;
  return { go, ctx, run: () => go.run(inst) };
}

// Frame helpers: 8-byte words at p, as Go lays them out.
const P = 1024; // frame address: the arguments start here, and sp = P - 8
const HEAP = 8192; // strings and slices
function putU64(ctx, a, lo, hi = 0) {
  const m = ctx.mem();
  m.setUint32(a, lo, true);
  m.setUint32(a + 4, hi, true);
}
function putString(ctx, a, s, at = HEAP) {
  const b = new TextEncoder().encode(s);
  new Uint8Array(ctx.inst.exports.memory.buffer, at, b.length).set(b);
  putU64(ctx, a, at);
  putU64(ctx, a + 8, b.length);
}
const putRef = (ctx, a, ref) => putU64(ctx, a, ref.lo, ref.hi);
const putNum = (ctx, a, x) => ctx.mem().setFloat64(a, x, true);
const getRef = (ctx, a) => ({ lo: ctx.mem().getUint32(a, true), hi: ctx.mem().getUint32(a + 4, true) });
const GLOBAL = { lo: 5, hi: 0x7ff80001 };
const val = (ctx, ref) => ctx.go._values[ref.lo];
// callGlobal(ctx, name): valueCall(globalThis, name, []), the result's ref.
function callGlobal(ctx, name) {
  putRef(ctx, P, GLOBAL);
  putString(ctx, P + 8, name);
  putU64(ctx, P + 24, HEAP + 4096);
  putU64(ctx, P + 32, 0);
  putU64(ctx, P + 40, 0);
  ctx.js("valueCall", P);
  return getRef(ctx, P + 48);
}

test("run calls _initialize, then marmot_js_start, and resolves when the program exits", async () => {
  let code;
  const { go, ctx, run } = start({ start: (c) => c.wasi.proc_exit(0) });
  go.exit = (c) => (code = c);
  await run();
  assert.deepEqual(ctx.calls, ["init", "start"]);
  assert.equal(code, 0);
  assert.equal(go.exited, true);
  assert.equal(go._inst, undefined);
});

test("an exit code reaches go.exit, and _resume afterwards throws as in gc", async () => {
  let code;
  const { go, run } = start({ start: (c) => c.wasi.proc_exit(3) });
  go.exit = (c) => (code = c);
  await run();
  assert.equal(code, 3);
  assert.throws(() => go._resume(), /Go program has already exited/);
});

test("an exit in _initialize does not start main", async () => {
  const { go, ctx, run } = start({ init: (c) => c.wasi.proc_exit(1) });
  go.exit = () => {};
  await run();
  assert.deepEqual(ctx.calls, ["init"]);
});

test("a trap ends the program with code 2 and rejects run", async () => {
  let code;
  const { go, run } = start({
    start: () => {
      throw new WebAssembly.RuntimeError("unreachable");
    },
  });
  go.exit = (c) => (code = c);
  await assert.rejects(run(), /unreachable/);
  assert.equal(code, 2);
  assert.equal(go.exited, true);
});

test("a module that is not a marmot js/wasm program gets a clear error", async () => {
  const go = new Go();
  const plain = new WebAssembly.Instance(new WebAssembly.Module(new Uint8Array([0, 0x61, 0x73, 0x6d, 1, 0, 0, 0])));
  await assert.rejects(go.run(plain), /marmot_js_start/);
  await assert.rejects(go.run({}), /WebAssembly.Instance expected/);
});

test("argv and env reach WASI args and environ, env sorted as gc sorts it", async () => {
  const seen = {};
  const read = (c, sizes, get) => {
    c.wasi[sizes](0, 4);
    const n = c.mem().getUint32(0, true);
    c.wasi[get](64, 512);
    const all = new Uint8Array(c.inst.exports.memory.buffer);
    const out = [];
    for (let i = 0; i < n; i++) {
      const p = c.mem().getUint32(64 + 4 * i, true);
      out.push(new TextDecoder().decode(all.subarray(p, all.indexOf(0, p))));
    }
    return out;
  };
  const { go, run } = start({
    start: (c) => {
      seen.args = read(c, "args_sizes_get", "args_get");
      seen.env = read(c, "environ_sizes_get", "environ_get");
      c.wasi.proc_exit(0);
    },
  });
  go.argv = ["js", "sp ace", "ü"];
  go.env = { B: "", A: "1=2" };
  go.exit = () => {};
  await run();
  assert.deepEqual(seen.args, ["js", "sp ace", "ü"]);
  assert.deepEqual(seen.env, ["A=1=2", "B="]);
});

test("fd_write sends each write to fs.writeSync once, with its fd", async () => {
  written.length = 0;
  const { go, run } = start({
    start: (c) => {
      const m = c.mem();
      new Uint8Array(c.inst.exports.memory.buffer).set(new TextEncoder().encode("héllo world\n"), HEAP);
      m.setUint32(0, HEAP, true);
      m.setUint32(4, 6, true);
      m.setUint32(8, HEAP + 6, true);
      m.setUint32(12, 7, true);
      assert.equal(c.wasi.fd_write(2, 0, 2, 32), 0);
      assert.equal(c.mem().getUint32(32, true), 13);
      assert.equal(c.wasi.fd_write(5, 0, 1, 32), 8); // EBADF
      c.wasi.proc_exit(0);
    },
  });
  go.exit = () => {};
  await run();
  assert.deepEqual(written, [[2, "héllo world\n"]]);
});

test("fds 0 to 2 are not terminals: the runtime reads filetype 2 as one and colours its output", async () => {
  const { go, run } = start({
    start: (c) => {
      for (const fd of [0, 1, 2]) {
        c.mem().setUint8(64, 0xff);
        assert.equal(c.wasi.fd_fdstat_get(fd, 64), 0);
        assert.notEqual(c.mem().getUint8(64), 2, "fd " + fd + " is a character device");
      }
      assert.equal(c.wasi.fd_fdstat_get(3, 64), 8); // EBADF
      c.wasi.proc_exit(0);
    },
  });
  go.exit = () => {};
  await run();
});

test("the returned nanoseconds schedule one timer that calls marmot_js_tick", async () => {
  const t0 = performance.now();
  let tickAt;
  const { go, ctx, run } = start({
    start: () => 5_000_000n,
    tick: (c) => {
      tickAt = performance.now();
      c.wasi.proc_exit(0);
    },
  });
  go.exit = () => {};
  const p = run();
  assert.equal(go._scheduledTimeouts.size, 1);
  await p;
  assert.deepEqual(ctx.calls, ["init", "start", "tick"]);
  assert.ok(tickAt - t0 >= 4, "tick after " + (tickAt - t0) + " ms");
  assert.equal(go._scheduledTimeouts.size, 0);
});

test("an earlier deadline replaces a later timer", async () => {
  let ticks = 0;
  const { go, run } = start({
    start: () => 10_000_000_000n, // 10 s
    resume: () => 2_000_000n,
    tick: (c) => {
      ticks++;
      c.wasi.proc_exit(0);
    },
  });
  go.exit = () => {};
  const p = run();
  const first = [...go._scheduledTimeouts.keys()];
  go._resume(); // from idle: 2 ms
  const second = [...go._scheduledTimeouts.keys()];
  assert.notDeepEqual(first, second);
  assert.equal(go._scheduledTimeouts.size, 1);
  const t = setTimeout(() => assert.fail("the 2 ms timer did not fire"), 2000);
  await p;
  clearTimeout(t);
  assert.equal(ticks, 1);
});

test("no timer for -1, and the exit clears a pending timer", async () => {
  let n = 0;
  const { go, run } = start({
    start: () => -1n,
    resume: (c) => {
      n++;
      if (n === 1) return 10_000_000_000n;
      c.wasi.proc_exit(0);
    },
    tick: () => assert.fail("tick after the exit"),
  });
  go.exit = () => {};
  const p = run();
  assert.equal(go._scheduledTimeouts.size, 0);
  go._resume();
  assert.equal(go._scheduledTimeouts.size, 1);
  go._resume();
  await p;
  assert.equal(go._scheduledTimeouts.size, 0);
});

test("valueGet, valueCall and valueNew read and write gc's frame offsets", async () => {
  const { go, run } = start({
    start: (c) => {
      // valueGet(globalThis, "Math"): the result at sp+32 = P+24
      putRef(c, P, GLOBAL);
      putString(c, P + 8, "Math");
      c.js("valueGet", P);
      const math = getRef(c, P + 24);
      assert.equal(math.hi, 0x7ff80001);
      assert.equal(val(c, math), Math);
      // valueCall(Math, "max", [3, 7.5]): the result at sp+56, ok at sp+64
      putRef(c, P, math);
      putString(c, P + 8, "max");
      putNum(c, HEAP + 64, 3);
      putNum(c, HEAP + 72, 7.5);
      putU64(c, P + 24, HEAP + 64);
      putU64(c, P + 32, 2);
      putU64(c, P + 40, 2);
      c.js("valueCall", P);
      assert.equal(c.mem().getFloat64(P + 48, true), 7.5);
      assert.equal(c.mem().getUint8(P + 56), 1);
      // valueCall(JSON, "parse", ["{"]): the SyntaxError, ok 0
      putRef(c, P, GLOBAL);
      putString(c, P + 8, "JSON");
      c.js("valueGet", P);
      const json = getRef(c, P + 24);
      putString(c, P, "{", HEAP + 256);
      c.js("stringVal", P);
      putRef(c, HEAP + 64, getRef(c, P + 16));
      putRef(c, P, json);
      putString(c, P + 8, "parse");
      putU64(c, P + 24, HEAP + 64);
      putU64(c, P + 32, 1);
      c.js("valueCall", P);
      assert.equal(c.mem().getUint8(P + 56), 0);
      assert.ok(val(c, getRef(c, P + 48)) instanceof SyntaxError);
      // valueNew(Date, [0]): the result at sp+40, ok at sp+48
      putRef(c, P, GLOBAL);
      putString(c, P + 8, "Date");
      c.js("valueGet", P);
      const date = getRef(c, P + 24);
      putRef(c, P, date);
      putRef(c, HEAP + 64, { lo: 1, hi: 0x7ff80000 }); // the number 0 is id 1
      putU64(c, P + 8, HEAP + 64);
      putU64(c, P + 16, 1);
      c.js("valueNew", P);
      assert.equal(c.mem().getUint8(P + 40), 1);
      assert.equal(val(c, getRef(c, P + 32)).getTime(), 0);
      // valueInvoke(parseInt, ["42"]): the result at sp+40, ok at sp+48
      putRef(c, P, GLOBAL);
      putString(c, P + 8, "parseInt");
      c.js("valueGet", P);
      const parseIntRef = getRef(c, P + 24);
      assert.equal(parseIntRef.hi, 0x7ff80004);
      putString(c, P, "42", HEAP + 256);
      c.js("stringVal", P);
      putRef(c, HEAP + 64, getRef(c, P + 16));
      putRef(c, P, parseIntRef);
      putU64(c, P + 8, HEAP + 64);
      putU64(c, P + 16, 1);
      c.js("valueInvoke", P);
      assert.equal(c.mem().getFloat64(P + 32, true), 42);
      assert.equal(c.mem().getUint8(P + 40), 1);
      // valueInstanceOf(date object, Date): the bool at sp+24
      putRef(c, P, getRef(c, P + 32));
      c.wasi.proc_exit(0);
    },
  });
  go.exit = () => {};
  await run();
});

test("strings round trip: stringVal, valuePrepareString, valueLoadString, valueLength", async () => {
  const { go, run } = start({
    start: (c) => {
      const s = "héllo, 世界 " + String.fromCharCode(0) + " end";
      putString(c, P, s);
      c.js("stringVal", P);
      const ref = getRef(c, P + 16);
      assert.equal(ref.hi, 0x7ff80002);
      putRef(c, P, ref);
      c.js("valuePrepareString", P);
      const bytesRef = getRef(c, P + 8);
      const n = c.mem().getUint32(P + 16, true);
      assert.equal(n, new TextEncoder().encode(s).length);
      putRef(c, P, bytesRef);
      putU64(c, P + 8, HEAP + 512);
      putU64(c, P + 16, n);
      putU64(c, P + 24, n);
      c.js("valueLoadString", P);
      assert.equal(new TextDecoder().decode(new Uint8Array(c.inst.exports.memory.buffer, HEAP + 512, n)), s);
      putRef(c, P, ref);
      c.js("valueLength", P);
      assert.equal(c.mem().getUint32(P + 8, true), s.length);
      c.wasi.proc_exit(0);
    },
  });
  go.exit = () => {};
  await run();
});

test("valueSet, valueDelete, valueIndex, valueSetIndex and valueInstanceOf", async () => {
  const { go, run } = start({
    start: (c) => {
      globalThis.harnessArr = [10, 20];
      putRef(c, P, GLOBAL);
      putString(c, P + 8, "harnessArr");
      c.js("valueGet", P);
      const arr = getRef(c, P + 24);
      // valueIndex(arr, 1): the result at sp+24
      putRef(c, P, arr);
      putU64(c, P + 8, 1);
      c.js("valueIndex", P);
      assert.equal(c.mem().getFloat64(P + 16, true), 20);
      // valueSetIndex(arr, 3, 7.5)
      putRef(c, P, arr);
      putU64(c, P + 8, 3);
      putNum(c, P + 16, 7.5);
      c.js("valueSetIndex", P);
      assert.equal(globalThis.harnessArr[3], 7.5);
      // valueSet(globalThis, "harnessX", "x") and valueDelete
      putString(c, P, "x", HEAP + 256);
      c.js("stringVal", P);
      const x = getRef(c, P + 16);
      putRef(c, P, GLOBAL);
      putString(c, P + 8, "harnessX");
      putRef(c, P + 24, x);
      c.js("valueSet", P);
      assert.equal(globalThis.harnessX, "x");
      putRef(c, P, GLOBAL);
      putString(c, P + 8, "harnessX");
      c.js("valueDelete", P);
      assert.equal("harnessX" in globalThis, false);
      // valueInstanceOf(arr, Array): the bool at sp+24
      putRef(c, P, GLOBAL);
      putString(c, P + 8, "Array");
      c.js("valueGet", P);
      const array = getRef(c, P + 24);
      putRef(c, P, arr);
      putRef(c, P + 8, array);
      c.js("valueInstanceOf", P);
      assert.equal(c.mem().getUint8(P + 16), 1);
      putRef(c, P, GLOBAL);
      c.js("valueInstanceOf", P);
      assert.equal(c.mem().getUint8(P + 16), 0);
      delete globalThis.harnessArr;
      c.wasi.proc_exit(0);
    },
  });
  go.exit = () => {};
  await run();
});

test("finalizeRef frees an id once Go dropped every reference, and the id is reused", async () => {
  const { go, run } = start({
    start: (c) => {
      const s = "a string value";
      putString(c, P, s);
      c.js("stringVal", P);
      const r1 = getRef(c, P + 16);
      putString(c, P, s);
      c.js("stringVal", P);
      assert.equal(getRef(c, P + 16).lo, r1.lo);
      assert.equal(c.go._goRefCounts[r1.lo], 2);
      putRef(c, P, r1);
      c.js("finalizeRef", P);
      assert.equal(c.go._values[r1.lo], s);
      c.js("finalizeRef", P);
      assert.equal(c.go._values[r1.lo], null);
      assert.deepEqual(c.go._idPool, [r1.lo]);
      putString(c, P, "another");
      c.js("stringVal", P);
      assert.equal(getRef(c, P + 16).lo, r1.lo);
      c.wasi.proc_exit(0);
    },
  });
  go.exit = () => {};
  await run();
});

test("copyBytesToGo and copyBytesToJS copy the shorter length and refuse other types", async () => {
  const { go, run } = start({
    start: (c) => {
      const u = new Uint8Array([9, 8, 7]);
      globalThis.harnessBytes = u;
      putRef(c, P, GLOBAL);
      putString(c, P + 8, "harnessBytes");
      c.js("valueGet", P);
      const ref = getRef(c, P + 24);
      // copyBytesToGo(dst []byte at sp+8, src at sp+32): n at sp+40, ok at sp+48
      putU64(c, P, HEAP);
      putU64(c, P + 8, 5);
      putU64(c, P + 16, 5);
      putRef(c, P + 24, ref);
      c.js("copyBytesToGo", P);
      assert.equal(c.mem().getUint32(P + 32, true), 3);
      assert.equal(c.mem().getUint8(P + 40), 1);
      assert.deepEqual([...new Uint8Array(c.inst.exports.memory.buffer, HEAP, 3)], [9, 8, 7]);
      // copyBytesToJS(dst at sp+8, src []byte at sp+16): n at sp+40, ok at sp+48
      new Uint8Array(c.inst.exports.memory.buffer, HEAP, 2).set([1, 2]);
      putRef(c, P, ref);
      putU64(c, P + 8, HEAP);
      putU64(c, P + 16, 2);
      putU64(c, P + 24, 2);
      c.js("copyBytesToJS", P);
      assert.equal(c.mem().getUint32(P + 32, true), 2);
      assert.equal(c.mem().getUint8(P + 40), 1);
      assert.deepEqual([...u], [1, 2, 7]);
      putRef(c, P, GLOBAL);
      c.js("copyBytesToJS", P);
      assert.equal(c.mem().getUint8(P + 40), 0);
      delete globalThis.harnessBytes;
      c.wasi.proc_exit(0);
    },
  });
  go.exit = () => {};
  await run();
});

test("a call that grows the memory still writes its result into the new memory", async () => {
  const { go, run } = start({
    start: (c) => {
      globalThis.harnessGrow = () => {
        c.inst.exports.memory.grow(1);
        return "grown";
      };
      assert.equal(val(c, callGlobal(c, "harnessGrow")), "grown");
      assert.equal(c.mem().getUint8(P + 56), 1);
      Object.defineProperty(globalThis, "harnessGrowGet", {
        configurable: true,
        get() {
          c.inst.exports.memory.grow(1);
          return 42;
        },
      });
      putRef(c, P, GLOBAL);
      putString(c, P + 8, "harnessGrowGet");
      c.js("valueGet", P);
      assert.equal(c.mem().getFloat64(P + 24, true), 42);
      delete globalThis.harnessGrow;
      delete globalThis.harnessGrowGet;
      c.wasi.proc_exit(0);
    },
  });
  go.exit = () => {};
  await run();
});

test("a Go function called inside an import runs nested: resume inline, its return ignored", async () => {
  let depthSeen, resumed = 0;
  const { go, run } = start({
    start: (c) => {
      const f = c.go._makeFuncWrapper(7);
      globalThis.harnessCallsGo = () => f("x");
      assert.equal(val(c, callGlobal(c, "harnessCallsGo")), "result of 7");
      delete globalThis.harnessCallsGo;
      return -1n;
    },
    resume: (c) => {
      resumed++;
      depthSeen = c.go._depth;
      c.go._pendingEvent.result = "result of " + c.go._pendingEvent.id;
      if (resumed === 1) return 1_000_000n;
      c.wasi.proc_exit(0);
    },
  });
  go.exit = () => {};
  const p = run();
  assert.equal(depthSeen, 1);
  assert.equal(go._scheduledTimeouts.size, 0, "the nested resume's 1 ms must not set a timer");
  // From idle, the same kind of wrapper enters through _enter.
  assert.equal(go._makeFuncWrapper(8)(), "result of 8");
  await p;
  assert.equal(resumed, 2);
});

test("an exit inside a nested Go call ends the program, not just the JavaScript call", async () => {
  let code, after = false;
  const { go, run } = start({
    start: (c) => {
      const f = c.go._makeFuncWrapper(1);
      globalThis.harnessCallsGo = () => f();
      callGlobal(c, "harnessCallsGo");
      after = true;
      return -1n;
    },
    resume: (c) => c.wasi.proc_exit(4),
  });
  go.exit = (c) => (code = c);
  await run();
  delete globalThis.harnessCallsGo;
  assert.equal(code, 4);
  assert.equal(after, false, "Go went on after its exit");
});
