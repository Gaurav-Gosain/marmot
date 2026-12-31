package codegen

import (
	"fmt"
	"go/token"
	"go/types"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"golang.org/x/tools/go/ssa"
)

// call emits a call and returns its result ("" if none).
func (f *funcGen) call(c *ssa.CallCommon, instr ssa.Instruction) string {
	if c.IsInvoke() {
		return f.invoke(c)
	}
	if call, ok := instr.(*ssa.Call); ok {
		if fn := f.m.p.goForBody(call); fn != nil {
			f.goForCall(call, fn)
			return ""
		}
	}
	if pl := f.regionCalls[instr]; pl != nil {
		return f.regionCall(c, pl)
	}
	if f.frameCalls[instr] {
		return f.callRegionClone(c, c.StaticCallee(), f.frameRegion())
	}
	if call, ok := instr.(*ssa.Call); ok && f.region == "" {
		if f.ctorSlot != "" && f.ctorSites[call] {
			return f.callSlotClone(c, c.StaticCallee(), f.ctorSlot) // the object goes into this clone's slot
		}
		if cs := f.m.p.ctorSlotCall(f.fn, call); cs != nil && f.stackOK[call] {
			if slot := f.ctorSlotAt(call, cs); slot != "" {
				f.reportAlloc(call, "new", cs.elem, "stack")
				f.zeroObjAt(slot, cs.elem) // before every call, not once at entry
				return f.callSlotClone(c, c.StaticCallee(), slot)
			}
		}
	}
	if fn := f.m.p.calleeFor(f.fn, c); f.region != "" && fn != nil && !c.IsInvoke() && fn.Signature.Results().Len() == 1 &&
		isPtrRepr(fn.Signature.Results().At(0).Type()) && f.m.p.regionCloneable(fn) {
		return f.callRegionClone(c, fn, f.region) // inside a clone: same region
	}
	switch fn := c.Value.(type) {
	case *ssa.Builtin:
		return f.builtin(fn, c.Args, instr)
	case *ssa.Function:
		if len(fn.FreeVars) == 0 {
			args := make([]string, len(c.Args))
			for i, a := range c.Args {
				args[i] = f.value(a)
			}
			f.curArgs = c.Args
			if r, ok := f.intrinsic(fn, args); ok {
				return r
			}
			if f.deferThunk || f.wrapClaim != "" {
				f.passDeferCallee(f.addressOf(f.m.funcRef(fn)))
			}
			if call, ok := instr.(*ssa.Call); ok {
				if slots := f.resultSlots(call, fn); slots != nil {
					return f.callIntoSlots(c, fn, slots)
				}
			}
			if f.gpuKernel != nil {
				return f.gpuMarker(fn, f.directCall(fn, args))
			}
			return f.directCall(fn, args)
		}
	}
	// Call through a func value: code pointer in word 0, closure as the
	// trailing hidden argument.
	fv := f.value(c.Value)
	f.nilCheck(fv)
	code := f.markAddr(f.op("llvm.load %s {alignment = 8 : i64} : %s -> !llvm.ptr", fv, f.pty(fv)))
	f.passDeferCallee(code)
	sig := c.Signature()
	params, ret := f.m.sigTypes(sig, true)
	args := make([]string, 0, len(c.Args)+1)
	for _, a := range c.Args {
		args = append(args, f.value(a))
	}
	args = f.refArgs(sigParamTypes(sig), args, 0)
	args = append(args, fv)
	return f.indirectCall(code, args, params, ret)
}

func (f *funcGen) indirectCall(code string, args, params []string, ret string) string {
	t := fmt.Sprintf("!llvm.ptr, (%s) -> %s", strings.Join(params, ", "), retOrVoid(ret))
	attr := ""
	if f.noinlineCalls {
		attr = " {no_inline}"
	}
	args = f.gcArgs(args)
	f.fresh = nil
	if ret == "" {
		f.emit("llvm.call %s(%s)%s : %s", code, strings.Join(args, ", "), attr, t)
		return ""
	}
	return f.op("llvm.call %s(%s)%s : %s", code, strings.Join(args, ", "), attr, t)
}

// invoke calls an interface method through the itab.
func (f *funcGen) invoke(c *ssa.CallCommon) string {
	if r, ok := f.devirtualize(c); ok {
		return r
	}
	if f.goOps() {
		x := f.value(c.Value)
		it := c.Value.Type().Underlying().(*types.Interface)
		idx := ifaceMethodIndex(it, c.Method)
		params, ret := f.m.sigTypes(stripRecv(c.Method.Type().(*types.Signature)), false)
		args := make([]string, len(c.Args))
		for i, a := range c.Args {
			args[i] = f.value(a)
		}
		text := fmt.Sprintf("go.iface_call %s[%d](%s) : (%s) -> %s", x, idx, strings.Join(args, ", "), strings.Join(params, ", "), retOrVoid(ret))
		if ret == "" {
			f.emit("%s", text)
			return ""
		}
		return f.op("%s", text)
	}
	x := f.value(c.Value)
	tab := f.extractRaw(x, tIface, 0)
	data := f.extractRaw(x, tIface, 1)
	f.nilCheck(tab)
	it := c.Value.Type().Underlying().(*types.Interface)
	idx := ifaceMethodIndex(it, c.Method)
	slot := f.gepByte(tab, f.m.p.itabFun(idx))
	code := f.markAddr(f.op("llvm.load %s "+f.ptrAlign()+" : %s -> !llvm.ptr", slot, f.pty(slot)))
	f.passDeferCallee(code)
	sig := c.Method.Type().(*types.Signature)
	params, ret := f.m.sigTypes(stripRecv(sig), false)
	params = append([]string{tP}, params...)
	args := []string{data}
	for _, a := range c.Args {
		args = append(args, f.value(a))
	}
	args = f.refArgs(sigParamTypes(stripRecv(sig)), args, 1)
	return f.indirectCall(code, args, params, ret)
}

// funcValueSym returns the symbol of a constant closure object for fn.
func (m *moduleGen) funcValueSym(fn *ssa.Function) string {
	target := m.funcRef(fn)
	if len(fn.FreeVars) > 0 {
		panic(fmt.Sprintf("funcValueSym: %v has free variables", fn))
	}
	wsym := target + "$fv"
	csym := target + "$fv.c"
	if m.defined[csym] {
		return csym
	}
	// Keep the closure object here. We may not have seen the imported
	// instance yet: arguments are evaluated before the callee's funcRef.
	if m.imports != nil && m.p.owner[fn] == m.pkg && fn.Parent() == nil &&
		fn.Signature.Recv() == nil && fn.Synthetic == "" && len(fn.Blocks) != 0 && !mayRecover(fn) {
		m.imports.adapters = append(m.imports.adapters, fn)
	} else {
		m.funcValueWrapper(fn, target)
	}
	m.constGlobal(csym, "linkonce_odr", true, cStruct(cAddr(wsym)))
	return csym
}

// funcValueWrapper emits the wrapper with the hidden closure parameter.
func (m *moduleGen) funcValueWrapper(fn *ssa.Function, target string) {
	wsym := target + "$fv"
	params, ret := m.signature(fn)
	var b strings.Builder
	fmt.Fprintf(&b, "  llvm.func linkonce_odr %s(", mlir.Symbol(wsym))
	var args []string
	for i, t := range params {
		fmt.Fprintf(&b, "%%a%d: %s, ", i, t)
		args = append(args, fmt.Sprintf("%%a%d", i))
	}
	b.WriteString("%ctx: " + tP + ")")
	if ret != "" {
		b.WriteString(" -> " + ret)
	}
	// A deferred func value whose function may run recover (g := f;
	// defer g(), h := T.M; defer h(t)): the wrapper is a frame between the
	// deferring call and the function, which recover must see through, as
	// the $ifn and synthetic wrappers do (recoverwrap.go). wasm uses its
	// own token scheme.
	wrapRecover := m.p.opts.GOARCH != "wasm" && mayRecover(fn) && m.p.runtimeFunc("recoverWrapEnter") != nil
	exit := ""
	if wrapRecover {
		b.WriteString(" attributes {no_unwind, no_inline, passthrough = [[\"disable-tail-calls\", \"true\"], [\"frame-pointer\", \"all\"], \"nooutline\"]} {\n")
		enter := m.funcRef(m.p.runtimeFunc("recoverWrapEnter"))
		fmt.Fprintf(&b, "    %%wz = llvm.mlir.constant(0 : i32) : i32\n")
		fmt.Fprintf(&b, "    %%wfp = llvm.call_intrinsic \"llvm.frameaddress.p0\"(%%wz) : (i32) -> !llvm.ptr\n")
		fmt.Fprintf(&b, "    %%wfpi = llvm.ptrtoint %%wfp : !llvm.ptr to i64\n")
		fmt.Fprintf(&b, "    %%wold = llvm.call %s(%%wfpi) : (i64) -> i64\n", mlir.Symbol(enter))
		exit = fmt.Sprintf("    llvm.call %s(%%wold) : (i64) -> ()\n", mlir.Symbol(m.funcRef(m.p.runtimeFunc("recoverWrapExit"))))
	} else {
		b.WriteString(" attributes {no_unwind, passthrough = [[\"frame-pointer\", \"non-leaf\"]]} {\n")
	}
	sig := fmt.Sprintf("(%s) -> %s", strings.Join(params, ", "), retOrVoid(ret))
	if ret == "" {
		fmt.Fprintf(&b, "    llvm.call %s(%s) : %s\n%s    llvm.return\n  }\n", mlir.Symbol(target), strings.Join(args, ", "), sig, exit)
	} else {
		fmt.Fprintf(&b, "    %%r = llvm.call %s(%s) : %s\n%s    llvm.return %%r : %s\n  }\n", mlir.Symbol(target), strings.Join(args, ", "), sig, exit, ret)
	}
	m.defined[wsym] = true
	m.defs.WriteString(b.String())
}

// makeClosure allocates a closure object {code, free variables...}.
func (f *funcGen) makeClosure(v *ssa.MakeClosure) {
	fn := v.Fn.(*ssa.Function)
	sym := f.m.funcRef(fn)
	byv := f.m.p.byValueFreeVars(fn)
	// Captured values: by value where the variable is settled (see
	// byValueFreeVars), else the variable's address.
	btypes := make([]types.Type, len(v.Bindings))
	bvals := make([]string, len(v.Bindings))
	for i, b := range v.Bindings {
		btypes[i] = b.Type()
		if byv[i] {
			btypes[i] = b.Type().(*types.Pointer).Elem()
			bvals[i] = f.load(f.value(b), btypes[i])
		} else {
			bvals[i] = f.value(b)
		}
	}
	fields := []*types.Var{types.NewField(token.NoPos, nil, "F", types.Typ[types.UnsafePointer], false)}
	for i := range v.Bindings {
		fields = append(fields, types.NewField(token.NoPos, nil, fmt.Sprintf("X%d", i), btypes[i], false))
	}
	st := types.NewStruct(fields, nil)
	if f.stackOK[v] && f.frameFull(f.m.p.opts.Sizes.Sizeof(st)) == "" {
		f.reportAlloc(v, "closure", st, "stack")
		// The closure does not escape: build it in the frame.
		mt := f.tm.memType(st)
		obj := f.alloca(mt, 8, f.m.p.opts.Sizes.Sizeof(st))
		f.emit("llvm.store %s, %s {alignment = 8 : i64} : !llvm.ptr, %s", f.addressOf(sym), obj, f.pty(obj))
		for i := range v.Bindings {
			f.store(bvals[i], f.gep(obj, mt, 0, i+1), btypes[i])
		}
		f.vals[v] = obj
		return
	}
	f.reportAlloc(v, "closure", st, "heap")
	anyBig := false
	for _, t := range btypes {
		anyBig = anyBig || f.tm.isBig(t)
	}
	if f.goOps() && !anyBig {
		args := make([]string, len(v.Bindings))
		tys := make([]string, len(v.Bindings))
		for i := range v.Bindings {
			args[i] = bvals[i]
			tys[i] = f.tm.valType(btypes[i])
		}
		f.vals[v] = f.op("go.make_closure %s(%s), %s : (%s) -> !llvm.ptr", mlir.Symbol(sym),
			strings.Join(args, ", "), mlir.Symbol(f.m.typeDescSym(st)), strings.Join(tys, ", "))
		return
	}
	obj := f.newObject(st)
	mt := f.tm.memType(st)
	code := f.addressOf(sym)
	f.emit("llvm.store %s, %s {alignment = 8 : i64} : !llvm.ptr, %s", code, obj, f.pty(obj))
	for i := range v.Bindings {
		p := f.gep(obj, mt, 0, i+1)
		f.store(bvals[i], p, btypes[i])
	}
	f.vals[v] = obj
}

// builtin emits a call to a builtin function.
func (f *funcGen) builtin(b *ssa.Builtin, args []ssa.Value, instr ssa.Instruction) string {
	switch b.Name() {
	case "len", "cap":
		return f.lenCap(b.Name(), args[0])
	case "print", "println":
		f.print(b.Name() == "println", args)
		return ""
	case "append":
		f.reuseNow = f.reuseAppend[instr]
		f.stackNow = f.appendStack[instr]
		r := f.append(args[0], args[1])
		f.reuseNow, f.stackNow = false, ""
		return r
	case "copy":
		dst := f.value(args[0])
		src := f.value(args[1])
		st := f.tm.valType(args[1].Type())
		dp, dl := f.extractRaw(dst, tSlice, 0), f.extractRaw(dst, tSlice, 1)
		sp, sl := f.extractRaw(src, st, 0), f.extractRaw(src, st, 1)
		if et := args[0].Type().Underlying().(*types.Slice).Elem(); optWB && hasPointers(et) {
			// The runtime's copy marks the cards of dst (rt_wbmove).
			return f.rtcall("typedslicecopy", f.typeDesc(et), dp, dl, sp, sl)
		}
		es := f.constInt(f.elemSize(args[0].Type()), mlir.I64)
		f.callTag = f.copyTag(args[0].Type().Underlying().(*types.Slice).Elem()) // checked by verify/check -cards
		r := f.rtcall("slicecopy", dp, dl, sp, sl, es)
		f.callTag = ""
		return r
	case "ssa:wrapnilchk":
		p := f.value(args[0])
		f.nilCheck(p)
		return p
	case "real", "imag":
		x := f.value(args[0])
		i := 0
		if b.Name() == "imag" {
			i = 1
		}
		return f.extractRaw(x, f.tm.valType(args[0].Type()), i)
	case "complex":
		re, im := f.value(args[0]), f.value(args[1])
		return f.build(f.tm.valType(instr.(ssa.Value).Type()), re, im)
	case "min", "max":
		return f.minMax(b.Name() == "min", args, instr.(ssa.Value).Type())
	case "panic":
		// Only reached as a deferred call (defer panic(v)); a direct panic
		// is an ssa.Panic instruction. gopanic does not return.
		f.rtcall("gopanic", f.value(args[0]))
		return ""
	case "recover":
		if f.deferThunk {
			// defer recover(): recover is the deferred function itself, not
			// called by one, so it returns nil and stops nothing (spec).
			return f.zero(f.tm.valType(types.NewInterfaceType(nil, nil)))
		}
		if f.m.p.opts.GOARCH == "wasm" {
			tok := f.recoverTok
			if tok == "" {
				tok = f.constInt(2, mlir.I64)
			}
			return f.rtcall("gorecover", tok)
		}
		return f.rtcall("gorecover", f.frameAddr())
	case "ssa:deferstack":
		f.setjmp()
		return f.frame
	case "close":
		f.rtcall("closechan", f.value(args[0]))
		return ""
	case "delete":
		f.mapDelete(args[0], args[1])
		return ""
	case "clear":
		f.clear(args[0])
		return ""
	case "Sizeof", "Alignof":
		// Constant except in instantiated generic code.
		t := args[0].Type()
		n := f.m.p.opts.Sizes.Sizeof(t)
		if b.Name() == "Alignof" {
			n = f.m.p.opts.Sizes.Alignof(t)
		}
		return f.constInt(n, mlir.I64)
	case "Add": // unsafe.Add
		p := f.value(args[0])
		n := f.toInt64(f.value(args[1]), args[1].Type())
		return f.derived(p, f.op("llvm.getelementptr %s[%s] : (%s, i64) -> %s, i8", p, n, f.pty(p), f.pty(p)))
	case "StringData", "SliceData":
		x := f.value(args[0])
		return f.extractRaw(x, f.tm.valType(args[0].Type()), 0)
	case "String": // unsafe.String
		p := f.value(args[0])
		n := f.toInt64(f.value(args[1]), args[1].Type())
		f.rtcall("unsafestring", p, n)
		return f.makeString(p, n)
	case "Slice": // unsafe.Slice
		p := f.value(args[0])
		n := f.toInt64(f.value(args[1]), args[1].Type())
		et := args[0].Type().Underlying().(*types.Pointer).Elem()
		f.rtcall("unsafeslice", f.typeDesc(et), p, n)
		return f.build(tSlice, p, n, n)
	}
	f.fail(token.NoPos, "internal error: no lowering for builtin %s", b.Name())
	return ""
}

// toInt64 widens an integer register value to i64.
func (f *funcGen) toInt64(x string, t types.Type) string {
	vt := f.tm.valType(t)
	if vt == mlir.I64 {
		return x
	}
	if isSigned(t) {
		return f.op("llvm.sext %s : %s to i64", x, vt)
	}
	return f.op("llvm.zext %s : %s to i64", x, vt)
}

func (f *funcGen) elemSize(sliceType types.Type) int64 {
	var et types.Type
	switch u := sliceType.Underlying().(type) {
	case *types.Slice:
		et = u.Elem()
	case *types.Basic:
		return 1
	case *types.Pointer:
		et = u.Elem().Underlying().(*types.Array).Elem()
	case *types.Array:
		et = u.Elem()
	}
	return f.m.p.opts.Sizes.Sizeof(et)
}

func (f *funcGen) lenCap(name string, x ssa.Value) string {
	t := x.Type()
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return f.extractRaw(f.value(x), tString, 1)
	case *types.Slice:
		i := 1
		if name == "cap" {
			i = 2
		}
		return f.extractRaw(f.value(x), tSlice, i)
	case *types.Array:
		return f.constInt(u.Len(), mlir.I64)
	case *types.Pointer:
		return f.constInt(u.Elem().Underlying().(*types.Array).Len(), mlir.I64)
	case *types.Map:
		return f.rtcall("maplen", f.value(x))
	case *types.Chan:
		if name == "cap" {
			return f.rtcall("chancap", f.value(x))
		}
		return f.rtcall("chanlen", f.value(x))
	}
	f.fail(token.NoPos, "internal error: no lowering for %s of %v", name, t)
	return ""
}

func (f *funcGen) print(ln bool, args []ssa.Value) {
	f.rtcall("printlock")
	for i, a := range args {
		if ln && i > 0 {
			f.rtcall("printsp")
		}
		x := f.value(a)
		t := a.Type()
		switch u := t.Underlying().(type) {
		case *types.Basic:
			switch {
			case u.Info()&types.IsBoolean != 0:
				f.rtcall("printbool", x)
			case u.Info()&types.IsInteger != 0:
				v := f.toInt64(x, t)
				if u.Info()&types.IsUnsigned != 0 {
					f.rtcall("printuint", v)
				} else {
					f.rtcall("printint", v)
				}
			case u.Info()&types.IsFloat != 0:
				if u.Kind() == types.Float32 {
					f.rtcall("printfloat32", x)
				} else {
					f.rtcall("printfloat64", x)
				}
			case u.Info()&types.IsComplex != 0:
				if u.Kind() == types.Complex64 {
					f.rtcall("printcomplex64", x)
				} else {
					f.rtcall("printcomplex128", x)
				}
			case u.Info()&types.IsString != 0:
				f.rtcall("printstring", x)
			case u.Kind() == types.UnsafePointer:
				f.rtcall("printpointer", x)
			default:
				f.fail(a.Pos(), "cannot print %v", t)
			}
		case *types.Pointer, *types.Map, *types.Chan, *types.Signature:
			f.rtcall("printpointer", x)
		case *types.Slice:
			f.rtcall("printslice", f.extractRaw(x, tSlice, 0), f.extractRaw(x, tSlice, 1), f.extractRaw(x, tSlice, 2))
		case *types.Interface:
			if u.NumMethods() == 0 {
				f.rtcall("printeface", x)
			} else {
				f.rtcall("printiface", x)
			}
		default:
			f.fail(a.Pos(), "cannot print %v", t)
		}
	}
	if ln {
		f.rtcall("printnl")
	}
	f.rtcall("printunlock")
}

func (f *funcGen) minMax(isMin bool, args []ssa.Value, t types.Type) string {
	vt := f.tm.valType(t)
	acc := f.value(args[0])
	for _, a := range args[1:] {
		y := f.value(a)
		switch {
		case isInteger(t):
			pred := "slt"
			if !isSigned(t) {
				pred = "ult"
			}
			if !isMin {
				pred = strings.Replace(pred, "lt", "gt", 1)
			}
			c := f.op("llvm.icmp %q %s, %s : %s", pred, acc, y, vt)
			acc = f.op("llvm.select %s, %s, %s : i1, %s", c, acc, y, vt)
		case isFloat(t):
			name := "llvm.intr.maximum"
			if isMin {
				name = "llvm.intr.minimum"
			}
			acc = f.op("%s(%s, %s) : (%s, %s) -> %s", name, acc, y, vt, vt, vt)
		case isString(t):
			c := f.rtcall("cmpstring", acc, y)
			z := f.constInt(0, mlir.I64)
			pred := "slt"
			if !isMin {
				pred = "sgt"
			}
			lt := f.op("llvm.icmp %q %s, %s : i64", pred, c, z)
			acc = f.op("llvm.select %s, %s, %s : i1, %s", lt, acc, y, vt)
		default:
			f.fail(token.NoPos, "min/max of %v", t)
		}
	}
	return acc
}

// devirtualize turns an interface method call into direct calls guarded by
// itab comparisons when the closed world has few implementers. The indirect call stays as the fallback, so a dynamic type the
// analysis did not see (an itab built at run time) is still correct.
func (f *funcGen) devirtualize(c *ssa.CallCommon) (string, bool) {
	if f.m.p.usedMethods == nil {
		return "", false // dev: no whole-program implementer sets
	}
	max := 1
	if f.m.p.opts.Release {
		max = 3
	}
	iface := c.Value.Type()
	cands, ok := f.m.p.implementers(iface, max)
	if !ok || len(cands) == 0 {
		return "", false
	}
	x := f.value(c.Value)
	tab := f.extractRaw(x, tIface, 0)
	data := f.extractRaw(x, tIface, 1)
	sig := c.Method.Type().(*types.Signature)
	params, ret := f.m.sigTypes(stripRecv(sig), false)
	params = append([]string{tP}, params...)
	args := []string{data}
	for _, a := range c.Args {
		args = append(args, f.value(a))
	}
	args = f.refArgs(sigParamTypes(stripRecv(sig)), args, 1)
	args = f.gcArgs(args)
	done := f.newBlock()
	for _, t := range cands {
		mset := f.m.p.prog.MethodSets.MethodSet(t)
		sel := mset.Lookup(c.Method.Pkg(), c.Method.Name())
		if sel == nil {
			return "", false // cannot happen for an implementer; be safe
		}
		target := f.m.ifaceFunc(t, sel)
		want := f.addressOf(f.m.itabSym(t, iface))
		hit := f.op("llvm.icmp \"eq\" %s, %s : %s", f.gcv(tab), f.gcv(want), tP)
		yes, no := f.newBlock(), f.newBlock()
		f.emit("llvm.cond_br %s, %s, %s", hit, yes, no)
		fmt.Fprintf(f.b, "  %s:\n", yes)
		sigText := fmt.Sprintf("(%s) -> %s", strings.Join(params, ", "), retOrVoid(ret))
		f.passDeferCallee(f.addressOf(target))
		if ret == "" {
			f.emit("llvm.call %s(%s) : %s", mlir.Symbol(target), strings.Join(args, ", "), sigText)
			f.emit("llvm.br %s", done)
		} else {
			r := f.op("llvm.call %s(%s) : %s", mlir.Symbol(target), strings.Join(args, ", "), sigText)
			f.emit("llvm.br %s(%s : %s)", done, r, ret)
		}
		fmt.Fprintf(f.b, "  %s:\n", no)
	}
	// Fallback: the itab dispatch.
	f.nilCheck(tab)
	it := iface.Underlying().(*types.Interface)
	idx := ifaceMethodIndex(it, c.Method)
	slot := f.gepByte(tab, f.m.p.itabFun(idx))
	code := f.markAddr(f.op("llvm.load %s "+f.ptrAlign()+" : %s -> !llvm.ptr", slot, f.pty(slot)))
	f.passDeferCallee(code)
	r := f.indirectCall(code, args, params, ret)
	if ret == "" {
		f.emit("llvm.br %s", done)
		fmt.Fprintf(f.b, "  %s:\n", done)
		return "", true
	}
	f.emit("llvm.br %s(%s : %s)", done, r, ret)
	res := f.newVal()
	fmt.Fprintf(f.b, "  %s(%s: %s):\n", done, res, ret)
	return res, true
}
