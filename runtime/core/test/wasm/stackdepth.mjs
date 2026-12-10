// stackdepth.mjs: the deepest shadow stack chain of the wasm C runtime from
// each extern runtime function (make stack-depth, part of make test on wasm).
//
// A Go function checks the stack limit after its prologue (the backend's
// WasmStackCheck.cpp), and the limit lies RT_WASM_STACK_MARGIN bytes above
// the bottom of the stack (src/arch_wasm32.c). The C runtime has no checks, so
// a C call chain that starts just above the limit must fit in that margin, less
// a reserve. This tool computes every chain from clang's frame sizes
// (-fstack-usage) and the call graph of rtcore.bc (opt -passes=print-callgraph),
// and fails when a chain is longer than the margin less the reserve.
//
// A call to a function that is not C (a Go function, which checks its own
// frame, or a host import) ends a chain. What the call graph cannot bound fails
// unless the allow file names it, with a reason:
//
//   indirect FUNC TARGETS REASON
//                             FUNC makes indirect calls. TARGETS, a list
//                             with commas, names what they reach: C
//                             functions (the chains count them as callees),
//                             go (Go code, which checks its own frames),
//                             stack (a function that runs on another stack),
//                             host (a host import or a wasm exception) or
//                             unused (FUNC has no caller on this target: the
//                             check fails if the call graph shows one).
//   recursive FUNC N REASON   FUNC is in a call cycle that repeats at most N
//                             times; the chain counts N rounds of the cycle.
//   dynamic FUNC REASON       FUNC has a frame of dynamic size.
//   switch FUNC TARGET SIZE REASON
//                             FUNC runs TARGET on a stack of its own of SIZE
//                             bytes: TARGET's chain must fit in SIZE less the
//                             reserve, and it does not count on the caller's.
//
// The reserve covers what the measure leaves out: the backend links
// rtcore.bc into the program and optimizes them together, and inlining there
// can change frames a little.
//
// A line that starts with [asyncify] or [jspi] applies to that switch mode
// only (-mode, asyncify by default).
//
//   node stackdepth.mjs -mode asyncify|jspi -arch src/arch_wasm32.c -reserve N -allow FILE \
//     -callgraph FILE -entries FILE SU...
import { readFileSync } from "node:fs";

const args = process.argv.slice(2);
const opt = { su: [] };
for (let i = 0; i < args.length; i++) {
  const a = args[i];
  if (a.startsWith("-")) opt[a.slice(1)] = args[++i];
  else opt.su.push(a);
}
const fail = [];
const archSrc = readFileSync(opt.arch, "utf8");
const m = archSrc.match(/#define RT_WASM_STACK_MARGIN \(\(uintptr_t\)(\d+) << (\d+)\)/);
if (!m) {
  console.error("stackdepth: no RT_WASM_STACK_MARGIN in " + opt.arch);
  process.exit(2);
}
const margin = Number(m[1]) << Number(m[2]);
const reserve = Number(opt.reserve || 512);
const budget = margin - reserve;

// Frames: "src/gc.c:1548:gc_print_classes<TAB>1712<TAB>static".
const frame = new Map(), dynamic = new Set();
for (const f of opt.su) {
  for (const l of readFileSync(f, "utf8").split("\n")) {
    if (!l) continue;
    const [loc, size, qual] = l.split("\t");
    const name = loc.slice(loc.lastIndexOf(":") + 1);
    frame.set(name, Math.max(frame.get(name) || 0, Number(size)));
    if (qual && qual.startsWith("dynamic")) dynamic.add(name);
  }
}

// A source with no functions for the target has no .su file; a build
// without -fstack-usage has none at all.
if (frame.size < 100) {
  console.error(`stackdepth: frame sizes for ${frame.size} functions: build the runtime with -fstack-usage (make clean, then make)`);
  process.exit(2);
}

// Call graph: "Call graph node for function: 'f'<<0x..>>  #uses=1", then one
// line per call: "  CS<..> calls function 'g'" or "  CS<..> calls external node".
const calls = new Map(), indirect = new Set();
let cur = null;
for (const l of readFileSync(opt.callgraph, "utf8").split("\n")) {
  const n = l.match(/^Call graph node for function: '(.+)'<</);
  if (n) {
    cur = n[1];
    calls.set(cur, calls.get(cur) || new Set());
    continue;
  }
  if (l.startsWith("Call graph node <<null function>>")) {
    cur = null;
    continue;
  }
  if (!cur) continue;
  const c = l.match(/calls function '(.+)'$/);
  if (c && !c[1].startsWith("llvm.")) calls.get(cur).add(c[1]);
  else if (/calls external node/.test(l) && frame.has(cur)) indirect.add(cur);
}
const isC = (f) => frame.has(f) && calls.has(f);

// The allow file.
const allow = { indirect: new Map(), recursive: new Map(), dynamic: new Map(), switch: new Map() };
for (const l of readFileSync(opt.allow, "utf8").split("\n")) {
  const t = l.trim();
  if (!t || t.startsWith("#")) continue;
  let w = t.split(/\s+/);
  // A line that starts with [asyncify] or [jspi] is for that switch mode only.
  const m = w[0].match(/^\[(\w+)\]$/);
  if (m) {
    if (m[1] !== (opt.mode || "asyncify")) continue;
    w = w.slice(1);
  }
  const kind = w[0];
  if (kind === "indirect") allow.indirect.set(w[1], { targets: (w[2] || "").split(",").filter(Boolean), why: w.slice(3).join(" ") });
  else if (kind === "dynamic") allow.dynamic.set(w[1], w.slice(2).join(" "));
  else if (kind === "recursive") allow.recursive.set(w[1], { n: Number(w[2]), why: w.slice(3).join(" ") });
  else if (kind === "switch") allow.switch.set(w[1], { target: w[2], size: Number(w[3]), why: w.slice(4).join(" ") });
  else fail.push("allow file: unknown line: " + t);
}
for (const [kind, set] of Object.entries(allow)) {
  for (const f of set.keys()) if (!isC(f)) fail.push(`allow file: ${kind} ${f}: no such C function`);
}
for (const [f, a] of allow.indirect) {
  if (!a.targets.length || !a.why) fail.push(`allow file: indirect ${f}: name its targets and a reason`);
  for (const t of a.targets) {
    if (t === "go" || t === "stack" || t === "host") continue;
    if (t === "unused") {
      for (const [g, cs] of calls) if (cs.has(f)) fail.push(`allow file: indirect ${f} is marked unused, but ${g} calls it`);
      continue;
    }
    if (!isC(t)) fail.push(`allow file: indirect ${f}: target ${t}: no such C function`);
    else if (calls.has(f)) calls.get(f).add(t);
  }
}
for (const f of indirect) if (!allow.indirect.has(f) && !allow.switch.has(f)) fail.push(`${f} makes an indirect call: name it in the allow file (indirect or switch) with where its targets run`);
for (const f of dynamic) if (!allow.dynamic.has(f)) fail.push(`${f} has a frame of dynamic size: name it in the allow file (dynamic) with its bound`);

// Call cycles (Tarjan), among C functions.
const sccOf = new Map(), sccs = [];
{
  let idx = 0;
  const index = new Map(), low = new Map(), stack = [], on = new Set();
  const visit = (v) => {
    index.set(v, idx);
    low.set(v, idx++);
    stack.push(v);
    on.add(v);
    for (const w of calls.get(v)) {
      if (!isC(w) || allow.switch.has(v)) continue;
      if (!index.has(w)) {
        visit(w);
        low.set(v, Math.min(low.get(v), low.get(w)));
      } else if (on.has(w)) low.set(v, Math.min(low.get(v), index.get(w)));
    }
    if (low.get(v) === index.get(v)) {
      const s = [];
      let w;
      do {
        w = stack.pop();
        on.delete(w);
        s.push(w);
        sccOf.set(w, sccs.length);
      } while (w !== v);
      sccs.push(s);
    }
  };
  for (const f of calls.keys()) if (isC(f) && !index.has(f)) visit(f);
}
const rounds = sccs.map((s) => {
  const cyclic = s.length > 1 || calls.get(s[0]).has(s[0]);
  if (!cyclic) return 1;
  const named = s.filter((f) => allow.recursive.has(f));
  if (!named.length) {
    fail.push(`call cycle: ${s.join(" > ")}: name one of its functions in the allow file (recursive) with a bound`);
    return 1;
  }
  return Math.max(...named.map((f) => allow.recursive.get(f).n));
});

// Deepest chain from each function: a cycle counts its rounds times the sum of
// its frames, then the deepest way out of it.
const memo = new Map();
const deep = (f) => {
  if (!isC(f)) return { d: 0, path: [] };
  const k = sccOf.get(f);
  if (memo.has(k)) return memo.get(k);
  memo.set(k, { d: 0, path: [] }); // a cycle without an allow line: counted once
  const s = sccs[k];
  let own = 0;
  for (const g of s) own += frame.get(g);
  let best = { d: 0, path: [] };
  for (const g of s) {
    const sw = allow.switch.get(g);
    for (const c of calls.get(g)) {
      if (sccOf.get(c) === k || (sw && c === sw.target)) continue;
      const r = deep(c);
      if (r.d > best.d) best = r;
    }
  }
  const head = s.length > 1 || rounds[k] > 1 ? `[cycle x${rounds[k]}: ${s.join(",")}]:${own * rounds[k]}` : `${s[0]}:${own}`;
  const r = { d: own * rounds[k] + best.d, path: [head, ...best.path] };
  memo.set(k, r);
  return r;
};

const entries = readFileSync(opt.entries, "utf8")
  .split("\n")
  .map((l) => l.trim().split(/\s+/))
  .filter((w) => w.length >= 2 && w[w.length - 2] === "T")
  .map((w) => w[w.length - 1])
  .filter(isC);
const rows = entries.map((e) => ({ e, ...deep(e) })).sort((a, b) => b.d - a.d);
for (const r of rows) if (r.d > budget) fail.push(`${r.e}: a chain of ${r.d} bytes, more than ${budget} (margin ${margin} less reserve ${reserve}): ${r.path.join(" > ")}`);
for (const [f, sw] of allow.switch) {
  const r = deep(sw.target);
  console.log(`switch ${f}: ${sw.target} needs ${r.d} of its ${sw.size}-byte stack: ${r.path.slice(0, 10).join(" > ")}`);
  if (r.d > sw.size - reserve) fail.push(`switch ${f}: ${sw.target} needs ${r.d} bytes, more than its stack of ${sw.size} less the reserve ${reserve}`);
}
console.log(`${entries.length} entries, margin ${margin}, reserve ${reserve}; the deepest chains:`);
for (const r of rows.slice(0, 12)) console.log(String(r.d).padStart(6), r.e, "|", r.path.slice(0, 10).join(" > "));
if (fail.length) {
  for (const f of fail) console.log("FAIL stack-depth: " + f);
  process.exit(1);
}
console.log("ok   stack-depth: every chain fits in " + budget + " bytes");
