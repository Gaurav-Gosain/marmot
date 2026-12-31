package codegen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/constant"
	"go/types"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"golang.org/x/tools/go/ssa"
)

// typeWord returns the first word for an interface holding a T: the type
// descriptor for empty interfaces, the itab otherwise.
func (f *funcGen) typeWord(t, iface types.Type) string {
	if isEmptyInterface(iface) {
		return f.typeDesc(t)
	}
	return f.addressOf(f.m.itabSym(t, iface))
}

func (f *funcGen) makeInterface(v *ssa.MakeInterface) {
	t := v.X.Type()
	if _, isConst := v.X.(*ssa.Const); !isDirectIface(t) && !isConst && f.m.p.opts.Sizes.Sizeof(t) != 0 {
		where := "heap"
		if f.ctorSlot != "" && f.ctorSites[v] {
			where = "slot"
		} else if f.stackOK[v] {
			where = "stack"
		} else if b, ok := t.Underlying().(*types.Basic); ok && f.m.p.opts.Sizes.Sizeof(t) == 1 && b.Info()&(types.IsBoolean|types.IsInteger) != 0 {
			where = "static" // runtime.staticuint64s (scalarBox)
		}
		f.reportAlloc(v, "box", t, where)
	}
	if f.goOps() {
		var tab string
		if isEmptyInterface(v.Type()) {
			tab = f.m.typeDescSym(t)
		} else {
			tab = f.m.itabSym(t, v.Type())
		}
		data := f.slotBox(v)
		if data == "" {
			data = f.frameBox(v)
		}
		if data == "" {
			data = f.boxValue(v.X)
		}
		f.vals[v] = f.op("go.make_iface %s, %s", mlir.Symbol(tab), data)
		return
	}
	tw := f.typeWord(t, v.Type())
	data := f.slotBox(v) // the caller's slot (ctorslot.go)
	if data == "" {
		data = f.frameBox(v)
	}
	if data == "" {
		data = f.boxValue(v.X)
	}
	f.vals[v] = f.build(tIface, tw, data)
	// A data word just allocated or static makes the interface value need
	// no card when stored (wb.go).
	if optWB && (f.fresh[data] || f.addr0[data] && !f.stack0[data]) {
		f.markFresh(f.vals[v])
	} else if optWB && f.allocd[data] {
		f.allocd[f.vals[v]] = true
	}
}

// frameBox builds the box of v in a frame slot when the interface value does
// not escape (MARMOT_STACKBOX), else returns "".
func (f *funcGen) frameBox(v *ssa.MakeInterface) string {
	t := v.X.Type()
	if !f.stackOK[v] || f.frameFull(f.m.p.opts.Sizes.Sizeof(t)) != "" {
		return ""
	}
	data := f.alloca(f.tm.memType(t), f.m.p.opts.Sizes.Alignof(t), f.m.p.opts.Sizes.Sizeof(t))
	f.store(f.value(v.X), data, t)
	return data
}

// slotBox builds the box of v in the caller's slot when v is the object of
// this slot clone (ctorslot.go), else returns "".
func (f *funcGen) slotBox(v *ssa.MakeInterface) string {
	if f.ctorSlot == "" || !f.ctorSites[v] {
		return ""
	}
	f.store(f.value(v.X), f.ctorSlot, v.X.Type())
	return f.ctorSlot
}

// boxValue returns the interface data word for value x.
func (f *funcGen) boxValue(x ssa.Value) string {
	t := x.Type()
	if isDirectIface(t) {
		return f.toDataWord(f.value(x), t)
	}
	if f.m.p.opts.Sizes.Sizeof(t) == 0 {
		return f.addressOf(f.m.zeroBase())
	}
	if c, ok := x.(*ssa.Const); ok {
		if c.Value == nil && f.tm.isBig(t) {
			return f.addressOf(f.m.zeroGlobal(t)) // boxed values are never written
		}
		return f.addressOf(f.m.constBox(c))
	}
	if f.goOps() && !f.tm.isBig(t) {
		return f.op("go.box %s, %s : %s", mlir.Symbol(f.m.typeDescSym(t)), f.value(x), f.tm.valType(t))
	}
	if p := f.scalarBox(x, t); p != "" {
		return p
	}
	p := f.newObject(t)
	f.store(f.value(x), p, t)
	return p
}

// scalarBox boxes a value of a pointer-free basic type as gc does: one
// byte values point into runtime.staticuint64s (no call), 2, 4 and 8 byte
// values go through convT16/32/64, which return a static word for 0-255
// and allocate only otherwise. "" if t is not such a type.
func (f *funcGen) scalarBox(x ssa.Value, t types.Type) string {
	b, ok := t.Underlying().(*types.Basic)
	if !ok || b.Info()&(types.IsBoolean|types.IsInteger|types.IsFloat) == 0 || b.Info()&types.IsComplex != 0 {
		return ""
	}
	g, ok := f.m.p.runtime.Members["staticuint64s"].(*ssa.Global)
	if !ok {
		return ""
	}
	size := f.m.p.opts.Sizes.Sizeof(t)
	vt := f.tm.valType(t)
	v := f.value(x)
	if size == 1 {
		idx := v
		if vt != mlir.I64 {
			idx = f.op("llvm.zext %s : %s to i64", v, vt)
		}
		return f.gepDyn(f.addressOf(f.m.globalRef(g)), mlir.I64, idx)
	}
	it := fmt.Sprintf("i%d", size*8)
	if b.Info()&types.IsFloat != 0 {
		v = f.op("llvm.bitcast %s : %s to %s", v, vt, it)
	} else if vt != it {
		return "" // not an integer of its size in registers
	}
	return f.rtcall(fmt.Sprintf("convT%d", size*8), v)
}

// toDataWord converts a pointer-shaped value to its ptr representation.
func (f *funcGen) toDataWord(v string, t types.Type) string {
	if f.tm.valType(t) == tP {
		return v
	}
	// Single element struct or array holding a pointer.
	slot := f.spill(v, t)
	return f.op("llvm.load %s {alignment = 8 : i64} : %s -> %s", slot, f.pty(slot), tP)
}

// fromDataWord converts an interface data word to a value of type t.
func (f *funcGen) fromDataWord(data string, t types.Type) string {
	if isDirectIface(t) {
		if f.tm.valType(t) == tP {
			return data
		}
		slot := f.alloca(tP, 8, 8)
		f.emit("llvm.store %s, %s {alignment = 8 : i64} : %s, %s", f.gcv(data), slot, tP, f.pty(slot))
		return f.load(slot, t)
	}
	if f.m.p.opts.Sizes.Sizeof(t) == 0 {
		return f.zero(f.tm.valType(t))
	}
	if f.tm.isBig(t) {
		return data // boxed values are never written
	}
	return f.load(data, t)
}

// zeroBase is the address of all zero sized values: runtime.zerobase,
// which the allocator also returns for zero sized allocations.
func (m *moduleGen) zeroBase() string {
	if g, ok := m.p.runtime.Members["zerobase"].(*ssa.Global); ok {
		return m.globalRef(g)
	}
	sym := "runtime.zerobase.marmot"
	if !m.defined[sym] {
		m.constGlobal(sym, "linkonce_odr", true, cInt(0, mlir.I64))
	}
	return sym
}

// constBox makes a private constant holding the value of c, so converting
// a constant to an interface does not allocate.
func (m *moduleGen) constBox(c *ssa.Const) string {
	exact := "zero"
	if c.Value != nil {
		exact = c.Value.ExactString()
	}
	key := fmt.Sprintf("%s|%s", m.p.canonical(c.Type()), exact)
	if sym, ok := m.strs["box:"+key]; ok {
		return sym
	}
	sym := fmt.Sprintf(".box.%d", m.nstr)
	linkage := "private"
	if m.p.opts.Release && !m.p.opts.GoDialect {
		// Whole program -release in the llvm dialect imports function
		// bodies into other modules: the box must be reachable from them,
		// so it is named by content and shared (as go:str. data).
		h := sha256.Sum256([]byte(key))
		sym, linkage = "go:box."+hex.EncodeToString(h[:12]), "linkonce_odr"
	} else {
		m.nstr++
	}
	m.strs["box:"+key] = sym
	t := c.Type()
	mt := m.tm.memType(t)
	var val cv
	switch {
	case c.Value == nil:
		val = cZero(mt)
	case isString(t):
		val = m.cString(constant.StringVal(c.Value))
	case isBool(t):
		b := int64(0)
		if constant.BoolVal(c.Value) {
			b = 1
		}
		val = cInt(b, mlir.I8)
	case isInteger(t):
		var bits uint64
		if i, ok := constant.Int64Val(c.Value); ok {
			bits = uint64(i)
		} else {
			bits, _ = constant.Uint64Val(c.Value)
		}
		val = cInt(int64(bits), mt)
	case isFloat(t):
		fv, _ := constant.Float64Val(constant.ToFloat(c.Value))
		val = cFloat(fv, mt)
	case isComplex(t):
		et := complexElem(mt)
		re, _ := constant.Float64Val(constant.ToFloat(constant.Real(c.Value)))
		im, _ := constant.Float64Val(constant.ToFloat(constant.Imag(c.Value)))
		val = cAgg(mt, cFloat(re, et), cFloat(im, et))
	default:
		val = cZero(mt)
	}
	m.constGlobal(sym, linkage, true, val)
	return sym
}

func cFloat(v float64, typ string) cv { return cv{typ: typ, kind: cvFloat, f: v} }

// dynType returns the dynamic type descriptor of interface value x.
func (f *funcGen) dynType(x string, xt types.Type) string {
	w := f.extractRaw(x, tIface, 0)
	if isEmptyInterface(xt) {
		return w
	}
	// itab.typ, or nil for a nil interface.
	n := f.null()
	isNil := f.op("llvm.icmp \"eq\" %s, %s : %s", w, n, tP)
	nb, done := f.newBlock(), f.newBlock()
	f.emit("llvm.cond_br %s, %s(%s : %s), %s", isNil, done, n, tP, nb)
	fmt.Fprintf(f.b, "  %s:\n", nb)
	tp := f.gepByte(w, f.m.p.ptrSize()) // itab.typ
	t := f.op("llvm.load %s "+f.ptrAlign()+" : %s -> %s", tp, f.pty(tp), tP)
	f.emit("llvm.br %s(%s : %s)", done, t, tP)
	r := f.newVal()
	fmt.Fprintf(f.b, "  %s(%s: %s):\n", done, r, tP)
	return r
}

func (f *funcGen) typeAssert(v *ssa.TypeAssert) {
	if !v.CommaOk && isInterface(v.AssertedType) && types.Identical(v.AssertedType, v.X.Type()) {
		// x/tools' nil check before an interface method value (s.M with
		// s nil): gc panics with a nil pointer dereference there.
		x := f.value(v.X)
		isNil := f.op("llvm.icmp \"eq\" %s, %s : %s", f.extractRaw(x, tIface, 0), f.null(), tP)
		bad, ok := f.newBlock(), f.newBlock()
		f.emit("llvm.cond_br %s weights([1, 1000]), %s, %s", isNil, bad, ok)
		f.b.WriteString("  " + bad + ":\n")
		f.rtcall("panicmem")
		f.emit("llvm.unreachable")
		f.b.WriteString("  " + ok + ":\n")
		f.vals[v] = x
		return
	}
	if f.goOps() {
		f.typeAssertGo(v)
		return
	}
	x := f.value(v.X)
	xt := v.X.Type()
	at := v.AssertedType
	data := f.extractRaw(x, tIface, 1)
	if isInterface(at) {
		typ := f.dynType(x, xt)
		var tw string
		var ok string
		if isEmptyInterface(at) {
			tw = typ
			n := f.null()
			ok = f.op("llvm.icmp \"ne\" %s, %s : %s", f.gcv(typ), n, tP)
			if !v.CommaOk {
				f.branchCold(f.not(ok), func() {
					f.rtcall("assertE2I", f.typeDesc(at), typ) // panics for nil
					f.emit("llvm.unreachable")
				})
			}
		} else if v.CommaOk {
			if optItabCache {
				tw = f.itabCached(at, typ, true)
			} else {
				tw = f.rtcall("assertE2I2", f.typeDesc(at), typ)
			}
			n := f.null()
			ok = f.op("llvm.icmp \"ne\" %s, %s : %s", f.gcv(tw), n, tP)
		} else if optItabCache {
			tw = f.itabCached(at, typ, false)
		} else {
			tw = f.rtcall("assertE2I", f.typeDesc(at), typ)
		}
		if !v.CommaOk {
			f.vals[v] = f.build(tIface, tw, data)
			return
		}
		z := f.null()
		d := f.op("llvm.select %s, %s, %s : i1, %s", ok, f.gcv(data), z, tP)
		tw = f.op("llvm.select %s, %s, %s : i1, %s", ok, f.gcv(tw), z, tP)
		res := f.build(tIface, tw, d)
		f.vals[v] = f.build(f.tm.valType(v.Type()), res, ok)
		return
	}
	// Concrete type: compare the type word.
	var ok string
	want := f.typeDesc(at)
	// Itabs built at run time differ from compiler emitted ones, so compare
	// the dynamic type, not the itab.
	dyn := f.dynType(x, xt)
	ok = f.op("llvm.icmp \"eq\" %s, %s : %s", f.gcv(dyn), f.gcv(want), tP)
	if !v.CommaOk {
		f.branchCold(f.not(ok), func() {
			f.rtcall("panicTypeAssert", dyn, want, f.typeDesc(xt))
			f.emit("llvm.unreachable")
		})
		f.vals[v] = f.fromDataWord(data, at)
		return
	}
	vt := f.tm.valType(at)
	yes, done := f.newBlock(), f.newBlock()
	z := f.zeroOf(at)
	f.emit("llvm.cond_br %s, %s, %s(%s : %s)", ok, yes, done, f.asVal(z, vt), vt)
	fmt.Fprintf(f.b, "  %s:\n", yes)
	val := f.fromDataWord(data, at)
	f.emit("llvm.br %s(%s : %s)", done, f.asVal(val, vt), vt)
	r := f.newVal()
	fmt.Fprintf(f.b, "  %s(%s: %s):\n", done, r, vt)
	f.vals[v] = f.build(f.tm.valType(v.Type()), r, ok)
}

// changeInterface converts between interface types (always succeeds).
func (f *funcGen) changeInterface(v *ssa.ChangeInterface) {
	x := f.value(v.X)
	to := v.Type()
	if isEmptyInterface(to) {
		typ := f.dynType(x, v.X.Type())
		f.vals[v] = f.build(tIface, typ, f.extractRaw(x, tIface, 1))
		return
	}
	// Non-empty target: look up the itab, nil stays nil.
	typ := f.dynType(x, v.X.Type())
	n := f.null()
	isNil := f.op("llvm.icmp \"eq\" %s, %s : %s", f.gcv(typ), n, tP)
	nb, done := f.newBlock(), f.newBlock()
	f.emit("llvm.cond_br %s, %s(%s : %s), %s", isNil, done, n, tP, nb)
	fmt.Fprintf(f.b, "  %s:\n", nb)
	var tab string
	if optItabCache {
		tab = f.itabCached(to, typ, false)
	} else {
		tab = f.rtcall("assertE2I", f.typeDesc(to), typ)
	}
	f.emit("llvm.br %s(%s : %s)", done, tab, tP)
	r := f.newVal()
	fmt.Fprintf(f.b, "  %s(%s: %s):\n", done, r, tP)
	f.vals[v] = f.build(tIface, r, f.extractRaw(x, tIface, 1))
}

// typeAssertGo emits go.type_assert.
func (f *funcGen) typeAssertGo(v *ssa.TypeAssert) {
	x := f.value(v.X)
	xt := v.X.Type()
	at := v.AssertedType
	src := mlir.Symbol(f.m.typeDescSym(xt))
	dst := mlir.Symbol(f.m.typeDescSym(at))
	flags := ""
	if !isEmptyInterface(xt) {
		flags += " from_iface"
	}
	switch {
	case isEmptyInterface(at):
		flags += " to_any"
	case isInterface(at):
		flags += " to_iface"
	}
	if v.CommaOk {
		flags += " commaok"
	}
	text := fmt.Sprintf("go.type_assert %s, %s -> %s%s", x, src, dst, flags)
	if !v.CommaOk {
		r := f.op("%s", text)
		if isInterface(at) {
			f.vals[v] = r
		} else {
			f.vals[v] = f.fromDataWord(r, at)
		}
		return
	}
	r, ok := f.newVal(), f.newVal()
	f.emit("%s, %s = %s", r, ok, text)
	if isInterface(at) {
		f.vals[v] = f.build(f.tm.valType(v.Type()), r, ok)
		return
	}
	// Concrete target: the data word is null on failure; only unbox on success.
	vt := f.tm.valType(at)
	yes, done := f.newBlock(), f.newBlock()
	z := f.zeroOf(at)
	f.emit("llvm.cond_br %s, %s, %s(%s : %s)", ok, yes, done, f.asVal(z, vt), vt)
	fmt.Fprintf(f.b, "  %s:\n", yes)
	val := f.fromDataWord(r, at)
	f.emit("llvm.br %s(%s : %s)", done, f.asVal(val, vt), vt)
	res := f.newVal()
	fmt.Fprintf(f.b, "  %s(%s: %s):\n", done, res, vt)
	f.vals[v] = f.build(f.tm.valType(v.Type()), res, ok)
}
