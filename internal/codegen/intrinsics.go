package codegen

import (
	"go/constant"
	"go/token"
	"go/types"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"golang.org/x/tools/go/ssa"
)

// Atomic intrinsics: body-less functions in these packages are expanded
// inline (see lib/src/internal/runtime/atomic/atomic_marmot.go).
var atomicPkgs = map[string]bool{
	"internal/runtime/atomic": true,
	"sync/atomic":             true,
}

type atomicOp struct {
	kind string // load, store, rmw, cas
	rmw  string // add, xchg, and, or
	typ  string // i8, i32, i64, ptr
	ret  string // "new", "old", "none" for rmw
}

var atomicOps = map[string]atomicOp{
	"Load8": {"load", "", "i8", ""}, "Load": {"load", "", "i32", ""}, "Load64": {"load", "", "i64", ""},
	"Loadp":  {"load", "", "ptr", ""},
	"Store8": {"store", "", "i8", ""}, "Store": {"store", "", "i32", ""}, "Store64": {"store", "", "i64", ""},
	"StorepNoWB": {"store", "", "ptr", ""},
	"Xadd":       {"rmw", "add", "i32", "new"}, "Xadd64": {"rmw", "add", "i64", "new"},
	"Xchg8": {"rmw", "xchg", "i8", "old"}, "Xchg": {"rmw", "xchg", "i32", "old"}, "Xchg64": {"rmw", "xchg", "i64", "old"},
	"Cas": {"cas", "", "i32", ""}, "Cas64": {"cas", "", "i64", ""}, "Casp1": {"cas", "", "ptr", ""},
	"And8": {"rmw", "_and", "i8", "none"}, "Or8": {"rmw", "_or", "i8", "none"},
	"And": {"rmw", "_and", "i32", "none"}, "Or": {"rmw", "_or", "i32", "none"},
	"And32": {"rmw", "_and", "i32", "old"}, "Or32": {"rmw", "_or", "i32", "old"},
	"And64": {"rmw", "_and", "i64", "old"}, "Or64": {"rmw", "_or", "i64", "old"},
}

// cpuPkg is package cpu: hints to the processor, which marmot compiles to
// instructions and gc to nothing.
const cpuPkg = "github.com/Gaurav-Gosain/marmot/cpu"

// intrinsic expands a call to fn inline if it is an intrinsic. ok is false
// when fn is an ordinary function.
func (f *funcGen) intrinsic(fn *ssa.Function, args []string) (res string, ok bool) {
	if fn.Pkg != nil && fn.Pkg.Pkg.Path() == cpuPkg {
		switch fn.Name() {
		case "Prefetch":
			return f.prefetch(args), true
		case "Pause":
			f.pause()
			return "", true
		case "DotU8I8", "DotI8":
			return f.cpuDot(fn.Name(), args, fn.Signature.Results().At(0).Type()), true
		case "DotU8I8Acc", "DotI8Acc":
			f.cpuDotAcc(strings.TrimSuffix(fn.Name(), "Acc"), args)
			return "", true
		}
	}
	if fn.Pkg != nil && fn.Pkg.Pkg.Path() == "math/bits" && fn.Signature.Recv() == nil {
		if r, ok := f.bitsIntrinsic(fn, args); ok {
			return r, true
		}
	}
	if r, ok := f.trimFold(fn, args); ok {
		return r, true
	}
	if r, ok := f.mathBitCast(fn, args); ok {
		return r, true
	}
	if r, ok := f.mathIntrinsic(fn, args); ok {
		return r, true
	}
	if pkg := originPkg(fn); pkg != nil && pkg.Pkg.Path() == "sync/atomic" && !f.m.p.opts.Release {
		if op, ok := f.m.p.syncAtomicOp(fn); ok {
			return f.atomicIntrinsic(op, args)
		}
	}
	if !f.m.p.bodyless(fn) || fn.Pkg == nil {
		return "", false
	}
	if fn.Pkg.Pkg.Path() == "runtime" && fn.Name() == "getcallerfp" {
		return f.frameAddr(), true
	}
	if fn.Pkg.Pkg.Path() == "internal/abi" && (fn.Name() == "FuncPCABI0" || fn.Name() == "FuncPCABIInternal") {
		return f.funcPC(), true
	}
	if !atomicPkgs[fn.Pkg.Pkg.Path()] {
		return "", false
	}
	op, found := atomicOps[fn.Name()]
	if !found {
		return "", false
	}
	return f.atomicIntrinsic(op, args)
}

// prefetch expands cpu.Prefetch(addr, rw, locality) to llvm.prefetch of
// the data cache on amd64 and arm64, and to nothing on other targets. rw
// and locality must be constants: they are immediates of the instruction.
func (f *funcGen) prefetch(args []string) string {
	rw, ok1 := constIntArg(f.curArgs[1])
	loc, ok2 := constIntArg(f.curArgs[2])
	if !ok1 || !ok2 {
		f.fail(token.NoPos, "cpu.Prefetch: rw and locality must be constants")
	}
	if rw < 0 || rw > 1 || loc < 0 || loc > 3 {
		f.fail(token.NoPos, "cpu.Prefetch: rw must be cpu.Read or cpu.Write, and locality 0 to 3")
	}
	if a := f.m.p.opts.GOARCH; a != "amd64" && a != "arm64" {
		return ""
	}
	p := f.op("llvm.inttoptr %s : i64 to !llvm.ptr", args[0])
	f.emit("\"llvm.intr.prefetch\"(%s) <{cache = 1 : i32, hint = %d : i32, rw = %d : i32}> : (!llvm.ptr) -> ()", p, loc, rw)
	return ""
}

// pause expands cpu.Pause to the spin-wait hint of gc's procyield: PAUSE on
// amd64, YIELD (hint 1) on arm64, and nothing on other targets.
func (f *funcGen) pause() {
	switch f.m.p.opts.GOARCH {
	case "amd64":
		f.emit("llvm.call_intrinsic \"llvm.x86.sse2.pause\"() : () -> ()")
	case "arm64":
		one := f.op("llvm.mlir.constant(1 : i32) : i32")
		f.emit("llvm.call_intrinsic \"llvm.aarch64.hint\"(%s) : (i32) -> ()", one)
	}
}

// cpuDot expands cpu.DotU8I8 and cpu.DotI8 (cpu/dot.go) to vector IR that
// LLVM selects as pmaddubsw (unsigned by signed, each pair sum saturated to
// int16) or pmaddwd (signed by signed, exact) when the function is compiled
// for AVX2, and as SSE2 or scalar code otherwise. The shuffles come before
// the extensions for pmaddubsw and after the multiply for pmaddwd: those
// are the forms the x86 instruction selection matches.
func (f *funcGen) cpuDot(name string, args []string, res types.Type) string {
	f.nilCheckOf(f.curArgs[0], args[0])
	f.nilCheckOf(f.curArgs[1], args[1])
	r := f.dotLanes(name, args[0], args[1])
	slot := f.alloca("vector<8xi32>", 32, 32)
	f.emit("llvm.store %s, %s {alignment = 4 : i64} : vector<8xi32>, %s", r, slot, f.pty(slot))
	return f.load(slot, res)
}

// cpuDotAcc expands cpu.DotU8I8Acc and cpu.DotI8Acc(acc, a, b, scale): the
// lanes of the dot, converted and scaled, are added to *acc as one vector,
// so a loop of calls keeps acc in a register.
func (f *funcGen) cpuDotAcc(name string, args []string) {
	for i := range 3 {
		f.nilCheckOf(f.curArgs[i], args[i])
	}
	const v8f32 = "vector<8xf32>"
	r := f.dotLanes(name, args[1], args[2])
	acc := f.op("llvm.load %s {alignment = 4 : i64} : %s -> %s", args[0], f.pty(args[0]), v8f32)
	fl := f.op("llvm.sitofp %s : vector<8xi32> to %s", r, v8f32)
	u := f.op("llvm.mlir.undef : %s", v8f32)
	zero := f.op("llvm.mlir.constant(0 : i32) : i32")
	d := f.op("llvm.insertelement %s, %s[%s : i32] : %s", args[3], u, zero, v8f32)
	d = f.op("llvm.shufflevector %s, %s [0, 0, 0, 0, 0, 0, 0, 0] : %s", d, d, v8f32)
	m := f.op("llvm.fmul %s, %s%s : %s", fl, d, f.fastmathAttr(), v8f32)
	n := f.op("llvm.fadd %s, %s%s : %s", acc, m, f.fastmathAttr(), v8f32)
	f.emit("llvm.store %s, %s {alignment = 4 : i64} : %s, %s", n, args[0], v8f32, f.pty(args[0]))
}

// dotLanes returns the eight int32 lane sums of the dot of the 32 bytes at
// pa and pb, as a vector<8xi32>.
func (f *funcGen) dotLanes(name, pa, pb string) string {
	const v32i8, v16i32, v8i32 = "vector<32xi8>", "vector<16xi32>", "vector<8xi32>"
	mask := func(n, start, step int) string {
		s := make([]string, n)
		for i := range s {
			s[i] = strconv.Itoa(start + i*step)
		}
		return "[" + strings.Join(s, ", ") + "]"
	}
	even, odd := mask(16, 0, 2), mask(16, 1, 2)
	a := f.op("llvm.load %s {alignment = 1 : i64} : %s -> %s", pa, f.pty(pa), v32i8)
	b := f.op("llvm.load %s {alignment = 1 : i64} : %s -> %s", pb, f.pty(pb), v32i8)
	// Lane l is pair sum l plus pair sum l+8.
	lanes, highs := mask(8, 0, 1), mask(8, 8, 1)
	var l, h string
	switch name {
	case "DotU8I8":
		ext := func(v, kind, m string) string {
			h := f.op("llvm.shufflevector %s, %s %s : %s", v, v, m, v32i8)
			return f.op("llvm.%s %s : vector<16xi8> to %s", kind, h, v16i32)
		}
		pe := f.op("llvm.mul %s, %s : %s", ext(a, "zext", even), ext(b, "sext", even), v16i32)
		po := f.op("llvm.mul %s, %s : %s", ext(a, "zext", odd), ext(b, "sext", odd), v16i32)
		sum := f.op("llvm.add %s, %s : %s", pe, po, v16i32)
		lo := f.op("llvm.mlir.constant(dense<-32768> : %s) : %s", v16i32, v16i32)
		hi := f.op("llvm.mlir.constant(dense<32767> : %s) : %s", v16i32, v16i32)
		c := f.op("llvm.intr.smax(%s, %s) : (%s, %s) -> %s", sum, lo, v16i32, v16i32, v16i32)
		c = f.op("llvm.intr.smin(%s, %s) : (%s, %s) -> %s", c, hi, v16i32, v16i32, v16i32)
		// Through int16, as pmaddubsw, with the halves taken before the
		// extension: extending first lets LLVM fold the truncation away
		// before the instruction selection sees it.
		t := f.op("llvm.trunc %s : %s to vector<16xi16>", c, v16i32)
		th := func(m string) string {
			v := f.op("llvm.shufflevector %s, %s %s : vector<16xi16>", t, t, m)
			return f.op("llvm.sext %s : vector<8xi16> to %s", v, v8i32)
		}
		l, h = th(lanes), th(highs)
	case "DotI8":
		a32 := f.op("llvm.sext %s : %s to vector<32xi32>", a, v32i8)
		b32 := f.op("llvm.sext %s : %s to vector<32xi32>", b, v32i8)
		p := f.op("llvm.mul %s, %s : vector<32xi32>", a32, b32)
		pe := f.op("llvm.shufflevector %s, %s %s : vector<32xi32>", p, p, even)
		po := f.op("llvm.shufflevector %s, %s %s : vector<32xi32>", p, p, odd)
		s := f.op("llvm.add %s, %s : %s", pe, po, v16i32)
		l = f.op("llvm.shufflevector %s, %s %s : %s", s, s, lanes, v16i32)
		h = f.op("llvm.shufflevector %s, %s %s : %s", s, s, highs, v16i32)
	}
	return f.op("llvm.add %s, %s : %s", l, h, v8i32)
}

// constIntArg returns the value of v when it is an integer constant.
func constIntArg(v ssa.Value) (int64, bool) {
	c, ok := v.(*ssa.Const)
	if !ok || c.Value == nil || c.Value.Kind() != constant.Int {
		return 0, false
	}
	return constant.Int64Val(c.Value)
}

// atomicIntrinsic emits op on the address args[0], with the operands that
// follow, and the write barrier of a pointer store, swap or compare and
// swap.
func (f *funcGen) atomicIntrinsic(op atomicOp, args []string) (res string, ok bool) {
	t := op.typ
	if t == "ptr" {
		t = tP
	}
	if optGCPtr {
		args = f.gcArgs(args)
	}
	align := map[string]int{"i8": 1, "i32": 4, "i64": 8, "ptr": 8}[op.typ]
	if optWB && op.typ == "ptr" && op.kind != "load" && !f.onStack(args[0]) {
		// The new pointer value is the last argument of store, swap and
		// compare and swap.
		slot, nv := args[0], args[len(args)-1]
		switch {
		case f.m.cards():
			if !f.addr0[slot] {
				f.card(slot)
			}
		default:
			f.wbCheck(func() {
				f.wb(slot, nv)
			})
		}
	}
	switch op.kind {
	case "load":
		return f.op("llvm.load %s atomic seq_cst {alignment = %d : i64} : %s -> %s", args[0], align, f.pty(args[0]), t), true
	case "store":
		f.emit("llvm.store %s, %s atomic seq_cst {alignment = %d : i64} : %s, %s", args[1], args[0], align, t, f.pty(args[0]))
		return "", true
	case "rmw":
		name := op.rmw
		old := f.op("llvm.atomicrmw %s %s, %s seq_cst : %s, %s", name, args[0], args[1], f.pty(args[0]), t)
		switch op.ret {
		case "old":
			return old, true
		case "new":
			return f.op("llvm.add %s, %s : %s", old, args[1], t), true
		}
		return "", true
	case "cas":
		pair := f.op("llvm.cmpxchg %s, %s, %s seq_cst seq_cst : %s, %s", args[0], args[1], args[2], f.pty(args[0]), t)
		return f.op("llvm.extractvalue %s[1] : !llvm.struct<(%s, i1)>", pair, mlir.Inner(t)), true
	}
	return "", false
}

// syncAtomicOp maps an exported function or method of sync/atomic onto
// the operation intrinsic expands, as gc's compiler does: AddInt64 and
// (*atomic.Int64).Add become one atomic instruction at the call. They have
// Go bodies (lib/src/sync/atomic/atomic_marmot.go and the stock type.go),
// so the body-less rule of atomicOps does not reach them, and a dev build
// called them across packages, where nothing inlines. The bodies stay for
// function values. A method is expanded only when the value field v of its
// receiver is at offset 0, so the receiver pointer is the value's address;
// Bool (a uint32 read as a bool) and Value stay calls. Dev builds only for
// now: -release inlines most of these already, and expanding them there too
// changes release code (about 1 KB smaller per program), which waits for a
// timed comparison.
func (p *Program) syncAtomicOp(fn *ssa.Function) (atomicOp, bool) {
	name := fn.Name()
	typ := ""
	if recv := fn.Signature.Recv(); recv != nil {
		ptr, ok := recv.Type().(*types.Pointer)
		if !ok {
			return atomicOp{}, false
		}
		named, ok := types.Unalias(ptr.Elem()).(*types.Named)
		if !ok {
			return atomicOp{}, false
		}
		typ = syncAtomicTypes[named.Obj().Name()]
		st, ok := named.Underlying().(*types.Struct)
		if typ == "" || !ok {
			return atomicOp{}, false
		}
		at := -1
		for i := range st.NumFields() {
			if st.Field(i).Name() == "v" {
				at = i
			}
		}
		if at < 0 || p.opts.Sizes == nil {
			return atomicOp{}, false
		}
		fields := make([]*types.Var, st.NumFields())
		for i := range fields {
			fields[i] = st.Field(i)
		}
		if p.opts.Sizes.Offsetsof(fields)[at] != 0 {
			return atomicOp{}, false
		}
	} else {
		for _, prefix := range []string{"CompareAndSwap", "Load", "Store", "Swap", "Add", "And", "Or"} {
			if rest, ok := strings.CutPrefix(name, prefix); ok {
				if typ = syncAtomicTypes[rest]; typ == "" {
					return atomicOp{}, false
				}
				name = prefix
				break
			}
		}
		if typ == "" {
			return atomicOp{}, false
		}
	}
	switch name {
	case "Load":
		return atomicOp{"load", "", typ, ""}, true
	case "Store":
		return atomicOp{"store", "", typ, ""}, true
	case "Swap":
		return atomicOp{"rmw", "xchg", typ, "old"}, true
	case "CompareAndSwap":
		return atomicOp{"cas", "", typ, ""}, true
	}
	if typ == "ptr" {
		return atomicOp{}, false
	}
	switch name {
	case "Add":
		return atomicOp{"rmw", "add", typ, "new"}, true
	case "And":
		return atomicOp{"rmw", "_and", typ, "old"}, true
	case "Or":
		return atomicOp{"rmw", "_or", typ, "old"}, true
	}
	return atomicOp{}, false
}

// trimHelpers are the helpers of marmot's strings and bytes overlays
// (lib/src/strings/strings_marmot.go, lib/src/bytes/bytes_marmot.go) that
// trimFold calls, with the type of their second parameter; the first
// parameter and the result are the package's string or []byte.
// TestTrimHelpersMatchOverlay keeps them in step with the overlays, since
// a declaration by symbol has no type check.
var trimHelpers = map[string]string{
	"trimLeftByte": "byte", "trimRightByte": "byte",
	"trimLeftASCII": "*asciiSet", "trimRightASCII": "*asciiSet",
}

// trimFold expands a call of strings or bytes TrimLeft, TrimRight or Trim
// whose cutset is a constant of ASCII bytes into the overlay's own fast
// path: one byte calls trimLeftByte and trimRightByte; more bytes call
// trimLeftASCII and trimRightASCII with the cutset's [256]bool table as a
// constant of this module. Trim's s == "" check is the helpers' own (they
// loop zero times), and cutset is not empty. gc's inliner folds
// makeASCIISet of a constant cutset the same way; a dev build does not
// inline across packages, so it built the table on every call. Dev builds
// only: -release inlines and folds already. The helpers are unexported, so
// they are declared by symbol: in a dev build the package may come from
// export data, which has none of them.
func (f *funcGen) trimFold(fn *ssa.Function, args []string) (string, bool) {
	if f.m.p.opts.Release || fn.Pkg == nil || fn.Signature.Recv() != nil || len(f.curArgs) != 2 {
		return "", false
	}
	pkg := fn.Pkg.Pkg.Path()
	if pkg != "strings" && pkg != "bytes" {
		return "", false
	}
	name := fn.Name()
	if name != "TrimLeft" && name != "TrimRight" && name != "Trim" {
		return "", false
	}
	c, ok := f.curArgs[1].(*ssa.Const)
	if !ok || c.Value == nil || c.Value.Kind() != constant.String {
		return "", false
	}
	cut := constant.StringVal(c.Value)
	if cut == "" {
		return "", false
	}
	for i := range len(cut) {
		if cut[i] >= utf8.RuneSelf {
			return "", false
		}
	}
	st := tString
	if pkg == "bytes" {
		st = tSlice
	}
	call := func(helper, extraType, s, extra string) string {
		sym := pkg + "." + helper
		f.m.declareRaw(sym, []string{st, extraType}, st, "")
		a := f.gcArgs([]string{s, extra})
		return f.op("llvm.call %s(%s, %s) : (%s, %s) -> %s", mlir.Symbol(sym), a[0], a[1], st, extraType, st)
	}
	var kind, extra, extraType string
	if len(cut) == 1 {
		kind, extra, extraType = "Byte", f.constInt(int64(cut[0]), mlir.I8), mlir.I8
	} else {
		var table [256]byte
		for i := range len(cut) {
			table[cut[i]] = 1
		}
		kind, extra, extraType = "ASCII", f.addressOf(f.m.stringData(string(table[:]))), tP
	}
	s := args[0]
	if name != "TrimLeft" {
		s = call("trimRight"+kind, extraType, s, extra)
	}
	if name != "TrimRight" {
		s = call("trimLeft"+kind, extraType, s, extra)
	}
	return s, true
}

// originPkg is fn's package, or for an instance of a generic function or
// method (atomic.Pointer[T].Load) its generic's package.
func originPkg(fn *ssa.Function) *ssa.Package {
	if fn.Pkg != nil {
		return fn.Pkg
	}
	if o := fn.Origin(); o != nil {
		return o.Pkg
	}
	return nil
}

// syncAtomicTypes gives the LLVM type of the value of each sync/atomic
// function suffix (AddInt32) and receiver type (Int32). uintptr is 64 bit
// on every supported target.
var syncAtomicTypes = map[string]string{
	"Int32": "i32", "Uint32": "i32", "Int64": "i64", "Uint64": "i64", "Uintptr": "i64", "Pointer": "ptr",
}

// funcPC implements internal/abi.FuncPCABI0 and FuncPCABIInternal: the code
// address of a function value. A body-less libc_X_trampoline resolves to
// the C symbol named by its //go:cgo_import_dynamic directive.
func (f *funcGen) funcPC() string {
	arg := f.curArgs[0]
	if mi, ok := arg.(*ssa.MakeInterface); ok {
		if fn, ok := mi.X.(*ssa.Function); ok && len(fn.FreeVars) == 0 {
			sym := ""
			if f.m.p.bodyless(fn) && fn.Pkg != nil && strings.HasSuffix(fn.Name(), "_trampoline") {
				local := strings.TrimSuffix(fn.Name(), "_trampoline")
				if c, ok := f.m.p.dynamic[fn.Pkg.Pkg.Path()+"."+local]; ok {
					sym = c
					f.m.declareRaw(sym, nil, "", "")
				}
			}
			if sym == "" {
				sym = f.m.funcRef(fn)
				// The runtime core calls such an address through a C
				// function pointer: on wasm a Go word must be an i32
				// there (cCallbackWrapper).
				if f.m.p.opts.GOARCH == "wasm" && cWordSig(fn) {
					sym = f.m.cCallbackWrapper(sym, fn)
				}
			}
			return f.op("llvm.ptrtoint %s : !llvm.ptr to i64", f.addressOf(sym))
		}
	}
	// Dynamic func value: load the code pointer from the closure.
	x := f.value(arg)
	fv := f.extractRaw(x, tIface, 1)
	code := f.op("llvm.load %s {alignment = 8 : i64} : %s -> !llvm.ptr", fv, f.pty(fv))
	return f.op("llvm.ptrtoint %s : !llvm.ptr to i64", code)
}

// bitsIntrinsic lowers math/bits functions to LLVM intrinsics, as gc does.
func (f *funcGen) bitsIntrinsic(fn *ssa.Function, args []string) (string, bool) {
	name := fn.Name()
	width := func(suffix string) (string, int) {
		switch suffix {
		case "8":
			return "i8", 8
		case "16":
			return "i16", 16
		case "32":
			return "i32", 32
		}
		return "i64", 64 // "64" and "" (uint)
	}
	call := func(intr, t string, a ...string) string {
		ts := make([]string, len(a))
		for i := range a {
			ts[i] = t
		}
		return f.op("llvm.call_intrinsic %q(%s) : (%s) -> %s", intr, strings.Join(a, ", "), strings.Join(ts, ", "), t)
	}
	toInt := func(v, t string) string {
		if t == "i64" {
			return v
		}
		return f.op("llvm.zext %s : %s to i64", v, t)
	}
	for _, p := range []struct {
		prefix, intr string
	}{{"TrailingZeros", "cttz"}, {"LeadingZeros", "ctlz"}, {"Len", "ctlz"}, {"OnesCount", "ctpop"}} {
		if !strings.HasPrefix(name, p.prefix) {
			continue
		}
		t, w := width(strings.TrimPrefix(name, p.prefix))
		if strings.TrimPrefix(name, p.prefix) != "" && t == "i64" && strings.TrimPrefix(name, p.prefix) != "64" {
			return "", false
		}
		var r string
		if p.intr == "ctpop" {
			r = f.op("llvm.call_intrinsic \"llvm.ctpop.%s\"(%s) : (%s) -> %s", t, args[0], t, t)
		} else {
			fls := f.op("llvm.mlir.constant(false) : i1")
			r = f.op("llvm.call_intrinsic \"llvm.%s.%s\"(%s, %s) : (%s, i1) -> %s", p.intr, t, args[0], fls, t, t)
		}
		r = toInt(r, t)
		if p.prefix == "Len" {
			r = f.op("llvm.sub %s, %s : i64", f.constInt(int64(w), mlir.I64), r)
		}
		return r, true
	}
	switch {
	case strings.HasPrefix(name, "RotateLeft"):
		t, _ := width(strings.TrimPrefix(name, "RotateLeft"))
		k := args[1]
		if t != "i64" {
			k = f.op("llvm.trunc %s : i64 to %s", k, t)
		}
		return f.op("llvm.call_intrinsic \"llvm.fshl.%s\"(%s, %s, %s) : (%s, %s, %s) -> %s", t, args[0], args[0], k, t, t, t, t), true
	case strings.HasPrefix(name, "ReverseBytes"):
		t, w := width(strings.TrimPrefix(name, "ReverseBytes"))
		if w == 8 {
			return "", false
		}
		return call("llvm.bswap."+t, t, args[0]), true
	case strings.HasPrefix(name, "Reverse"):
		t, _ := width(strings.TrimPrefix(name, "Reverse"))
		return call("llvm.bitreverse."+t, t, args[0]), true
	case name == "Mul64" || name == "Mul":
		a := f.op("llvm.zext %s : i64 to i128", args[0])
		b := f.op("llvm.zext %s : i64 to i128", args[1])
		p := f.op("llvm.mul %s, %s : i128", a, b)
		lo := f.op("llvm.trunc %s : i128 to i64", p)
		hi := f.op("llvm.trunc %s : i128 to i64", f.op("llvm.lshr %s, %s : i128", p, f.op("llvm.mlir.constant(64 : i128) : i128")))
		return f.build(mlir.Struct(mlir.I64, mlir.I64), hi, lo), true
	case name == "Add64" || name == "Add":
		a := f.op("llvm.zext %s : i64 to i128", args[0])
		b := f.op("llvm.zext %s : i64 to i128", args[1])
		c := f.op("llvm.zext %s : i64 to i128", args[2])
		s := f.op("llvm.add %s, %s : i128", f.op("llvm.add %s, %s : i128", a, b), c)
		sum := f.op("llvm.trunc %s : i128 to i64", s)
		carry := f.op("llvm.trunc %s : i128 to i64", f.op("llvm.lshr %s, %s : i128", s, f.op("llvm.mlir.constant(64 : i128) : i128")))
		return f.build(mlir.Struct(mlir.I64, mlir.I64), sum, carry), true
	case name == "Sub64" || name == "Sub":
		d1 := f.op("llvm.sub %s, %s : i64", args[0], args[1])
		d := f.op("llvm.sub %s, %s : i64", d1, args[2])
		// borrowOut = ((^x & y) | (^(x ^ y) & diff)) >> 63, as in math/bits.
		m1 := f.constInt(-1, mlir.I64)
		nx := f.op("llvm.xor %s, %s : i64", args[0], m1)
		t1 := f.op("llvm.and %s, %s : i64", nx, args[1])
		xy := f.op("llvm.xor %s, %s : i64", args[0], args[1])
		nxy := f.op("llvm.xor %s, %s : i64", xy, m1)
		t2 := f.op("llvm.and %s, %s : i64", nxy, d)
		bo := f.op("llvm.lshr %s, %s : i64", f.op("llvm.or %s, %s : i64", t1, t2), f.constInt(63, mlir.I64))
		return f.build(mlir.Struct(mlir.I64, mlir.I64), d, bo), true
	}
	return "", false
}

// mathBitCasts are the math functions that reinterpret a float's bits, as
// the LLVM types of argument and result.
var mathBitCasts = map[string][2]string{
	"Float32bits":     {"f32", "i32"},
	"Float32frombits": {"i32", "f32"},
	"Float64bits":     {"f64", "i64"},
	"Float64frombits": {"i64", "f64"},
}

// mathBitCast expands a call of math.Float32bits, Float32frombits,
// Float64bits or Float64frombits into one bitcast, in every build mode, as
// gc's compiler does. Outside -release nothing inlines across packages, so
// each was a call, and one such call in a loop body kept the whole loop
// scalar (linalg gaps G6). The bodies stay for function values.
func (f *funcGen) mathBitCast(fn *ssa.Function, args []string) (string, bool) {
	if fn.Pkg == nil || fn.Pkg.Pkg.Path() != "math" || fn.Signature.Recv() != nil || len(args) != 1 {
		return "", false
	}
	t, ok := mathBitCasts[fn.Name()]
	if !ok {
		return "", false
	}
	return f.op("llvm.bitcast %s : %s to %s", args[0], t[0], t[1]), true
}

// mathIntrinsics are the functions of package math that become one
// instruction on every target (amd64 sqrtsd, andpd and orpd; arm64 fsqrt,
// fabs and bsl; wasm f64.sqrt, f64.abs and f64.copysign), as the LLVM
// intrinsic of the same meaning. Floor, Ceil, Trunc and RoundToEven are
// one instruction on arm64 (frintm, frintp, frintz, frintn), wasm and
// x86-64 v2 (roundsd); x86-64 v1 functions get a v2 copy and an exact
// expansion without libm (backend CpuOps.cpp), as gc checks for SSE4.1. gc expands the same calls (its ssagen
// intrinsics; sqrt is the body of Sqrt). Before, math.Sqrt ran Go's
// bit-by-bit software loop: 60 to 120 times slower than gc on numgo's
// ufunc.Sqrt. The Go bodies stay for function values. gcIntrinsicClass
// lists the math functions gc expands that are not here, and why.
//
// math.FMA is llvm.fma on amd64 and arm64 (mathIntrinsic). arm64 has
// FMADD. On amd64, a function that uses it gets an x86-64 v3 copy with
// VFMADD, and code without FMA calls the runtime's rt_fma, a port of Go's
// software FMA (backend CpuOps.cpp), as gc checks x86HasFMA. wasm has no
// fused multiply-add and keeps the Go body.
var mathIntrinsics = map[string]string{
	"Sqrt":        "llvm.sqrt.f64",
	"sqrt":        "llvm.sqrt.f64",
	"Abs":         "llvm.fabs.f64",
	"Copysign":    "llvm.copysign.f64",
	"Floor":       "llvm.floor.f64",
	"Ceil":        "llvm.ceil.f64",
	"Trunc":       "llvm.trunc.f64",
	"RoundToEven": "llvm.roundeven.f64",
}

// mathIntrinsic expands a call of a mathIntrinsics function into its LLVM
// intrinsic, in every build mode (tier 0 compiles them).
func (f *funcGen) mathIntrinsic(fn *ssa.Function, args []string) (string, bool) {
	if fn.Pkg == nil || fn.Pkg.Pkg.Path() != "math" || fn.Signature.Recv() != nil {
		return "", false
	}
	if fn.Name() == "FMA" && len(args) == 3 && (f.m.p.opts.GOARCH == "amd64" || f.m.p.opts.GOARCH == "arm64") {
		// The op form, which tier 0 compiles (FMADD on arm64, rt_fma on x86-64).
		return f.op("llvm.intr.fma(%s, %s, %s) : (f64, f64, f64) -> f64", args[0], args[1], args[2]), true
	}
	intr, ok := mathIntrinsics[fn.Name()]
	if !ok || len(args) != fn.Signature.Params().Len() {
		return "", false
	}
	ts := make([]string, len(args))
	for i := range ts {
		ts[i] = "f64"
	}
	return f.op("llvm.call_intrinsic %q(%s) : (%s) -> f64", intr, strings.Join(args, ", "), strings.Join(ts, ", ")), true
}
