package mgo

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"slices"
	"strconv"
)

// The Vulkan printer of the kernel IR (kir.go): a SPIR-V 1.4 compute
// shader. The bindings are those of the WGSL module (set 0, binding N), and
// the uniform block has the same 4-byte fields at the same offsets. The
// workgroup size is specialization constants 0, 1 and 2.
//
// Go semantics: each float operation has the NoContraction decoration, so
// no multiply fuses into an add, and the module asks for round to nearest
// even and for signed zeros, infinities and NaNs as IEEE 754 gives them. A
// float32 division and Sqrt run in the integer helpers of the WGSL printer
// (mgo_fdiv, mgo_fsqrt), since Vulkan allows 2.5 ulps for a division and 3
// for a square root. An index out of range and an integer division by zero
// record the check in the error word, as in WGSL. Shared variables start at
// zero (a null initializer: Vulkan 1.3's zero-initialized workgroup memory).

// vulkanBuild reports whether pkg's build runs kernels with Vulkan: the
// package gpu it imports has Vulkan true (gpu/vulkan_on.go, selected by the
// build tags), as metalBuild does for Metal.
func vulkanBuild(pkg *types.Package) bool {
	if pkg == nil {
		return false
	}
	for _, imp := range pkg.Imports() {
		if imp.Path() == GPUPath {
			c, ok := imp.Scope().Lookup("Vulkan").(*types.Const)
			return ok && c.Val().Kind() == constant.Bool && constant.BoolVal(c.Val())
		}
	}
	return false
}

const (
	spvFunction     = 7
	spvInput        = 1
	spvUniform      = 2
	spvWorkgroup    = 4
	spvStorage      = 12
	spvDecoBuiltIn  = 11
	spvDecoBinding  = 33
	spvDecoSet      = 34
	spvDecoOffset   = 35
	spvDecoStride   = 6
	spvDecoBlock    = 2
	spvDecoSpecID   = 1
	spvDecoNoContr  = 42
	spvDecoReadOnly = 24 // NonWritable
)

// GLSL.std.450 instructions.
const (
	glslRoundEven = 2
	glslFAbs      = 4
	glslFloor     = 8
	glslCeil      = 9
	glslSin       = 13
	glslCos       = 14
	glslTanh      = 21
	glslPow       = 26
	glslExp       = 27
	glslLog       = 28
	glslSqrt      = 31
	glslFMin      = 37
	glslUMin      = 38
	glslSMin      = 39
	glslFMax      = 40
	glslUMax      = 41
	glslSMax      = 42
	glslLdexp     = 53
	glslFindUMsb  = 75
)

// spvFunc is a function being written: its variables go to the entry block.
type spvFunc struct {
	vars, body spvSection
	open       bool  // the current block has no terminator yet
	label      spvID // the current block
}

type spvLoop struct {
	merge, cont spvID
	broke       bool
}

type spvVar struct {
	ptr   spvID
	t     kType
	class uint32
}

type spvGen struct {
	g       *kernelGen
	m       *spvModule
	f       *spvFunc
	lets    map[string]spvValue
	vars    map[string]spvVar
	slices  map[*kparam]spvID
	members map[string]int // uniform field: its index
	uni     spvID
	errVar  spvID
	threads map[string]spvID
	wsize   spvID
	loops   []*spvLoop
	globals []spvID // the entry point's interface
	fdiv    spvID
	fsqrt   spvID
	libs    map[string]spvID // the kmath functions by printed name
}

type spvValue struct {
	id spvID
	t  kType
}

// spirvModule is the kernel as SPIR-V words and their text.
func (g *kernelGen) spirvModule(r *KernelResult) ([]uint32, string) {
	m := newSpvModule()
	s := &spvGen{g: g, m: m, lets: map[string]spvValue{}, vars: map[string]spvVar{}, slices: map[*kparam]spvID{},
		members: map[string]int{}, threads: map[string]spvID{}}
	m.caps.add(opCapability, 0, 0, spvLit(1))    // Shader
	m.caps.add(opCapability, 0, 0, spvLit(4466)) // SignedZeroInfNanPreserve
	m.caps.add(opCapability, 0, 0, spvLit(4467)) // RoundingModeRTE
	m.glsl = m.id()
	m.imports.add(opExtInstImport, 0, m.glsl, "GLSL.std.450")
	m.textName[m.glsl] = "glsl"
	m.model.add(opMemoryModel, 0, 0, spvLit(0), spvLit(1))
	for _, t := range []struct {
		id spvID
		n  string
	}{{m.tVoid(), "void"}, {m.tBool(), "bool"}, {m.tInt(true), "int"}, {m.tInt(false), "uint"}, {m.tF32(), "float"}} {
		m.textName[t.id] = t.n
	}
	s.bindings(r)
	// The workgroup size: specialization constants 0, 1 and 2.
	u := m.tInt(false)
	var xyz []any
	for i := range 3 {
		c := m.id()
		m.globals.add(opSpecConstant, u, c, spvLit(1))
		m.decos.add(opDecorate, 0, 0, c, spvLit(spvDecoSpecID), spvLit(i))
		xyz = append(xyz, c)
	}
	s.wsize = m.id()
	m.globals.add(opSpecConstantComposite, m.tVec3u(), s.wsize, xyz...)
	m.decos.add(opDecorate, 0, 0, s.wsize, spvLit(spvDecoBuiltIn), spvLit(25))
	m.textName[s.wsize] = "mgo_wsize"
	for _, sh := range g.shared {
		t := m.typ(sh.t)
		v := m.id()
		m.globals.add(opVariable, m.ptr(spvWorkgroup, t), v, spvLit(spvWorkgroup), m.null(t))
		m.name(v, sh.name)
		s.vars[sh.name] = spvVar{v, sh.t, spvWorkgroup}
		s.globals = append(s.globals, v)
	}
	s.libs = map[string]spvID{}
	for _, l := range g.libs {
		s.libFunc(l)
	}
	main := m.id()
	m.name(main, "main")
	f := &spvFunc{}
	s.f = f
	entry := m.id()
	f.label, f.open = entry, true
	s.block(g.body)
	if f.open {
		f.body.add(opReturn, 0, 0)
	}
	var fn spvSection
	fn.add(opFunction, m.tVoid(), main, spvLit(0), m.tFunc(m.tVoid()))
	fn.add(opLabel, 0, entry)
	fn = append(fn, f.vars...)
	fn = append(fn, f.body...)
	fn.add(opFunctionEnd, 0, 0)
	m.funcs = append(fn, m.funcs...)
	args := []any{spvLit(5), main, "main"}
	for _, v := range s.globals {
		args = append(args, v)
	}
	m.entry.add(opEntryPoint, 0, 0, args...)
	m.modes.add(opExecutionMode, 0, 0, main, spvLit(17), spvLit(1), spvLit(1), spvLit(1)) // LocalSize: the builtin overrides it
	m.modes.add(opExecutionMode, 0, 0, main, spvLit(4461), spvLit(32))                    // SignedZeroInfNanPreserve
	m.modes.add(opExecutionMode, 0, 0, main, spvLit(4462), spvLit(32))                    // RoundingModeRTE
	return m.words(), m.text()
}

// bindings declares the slices, the uniform block and the error word with
// the bindings of r.
func (s *spvGen) bindings(r *KernelResult) {
	m := s.m
	u := m.tInt(false)
	type field struct {
		off  int
		name string
		t    spvID
	}
	var fields []field
	for i, p := range s.g.order {
		kp := r.Params[i]
		if kp.Binding >= 0 {
			elem := m.scalar(p.t)
			ra := m.once(fmt.Sprint("rta ", elem), func(id spvID) {
				m.globals.add(opTypeRuntimeArray, 0, id, elem)
				m.decos.add(opDecorate, 0, 0, id, spvLit(spvDecoStride), spvLit(4))
			})
			st := m.id()
			m.globals.add(opTypeStruct, 0, st, ra)
			m.decos.add(opDecorate, 0, 0, st, spvLit(spvDecoBlock))
			m.decos.add(opMemberDecorate, 0, 0, st, spvLit(0), spvLit(spvDecoOffset), spvLit(0))
			v := m.id()
			m.globals.add(opVariable, m.ptr(spvStorage, st), v, spvLit(spvStorage))
			m.decos.add(opDecorate, 0, 0, v, spvLit(spvDecoSet), spvLit(0))
			m.decos.add(opDecorate, 0, 0, v, spvLit(spvDecoBinding), spvLit(kp.Binding))
			if !kp.Written {
				m.decos.add(opDecorate, 0, 0, v, spvLit(spvDecoReadOnly))
			}
			m.name(v, p.name)
			s.slices[p] = v
			s.globals = append(s.globals, v)
		}
		if kp.Len >= 0 {
			fields = append(fields, field{kp.Len, p.name + "_len", u})
		}
		if kp.Offset >= 0 {
			t := u
			if p.t != kBool {
				t = m.scalar(p.t)
			}
			fields = append(fields, field{kp.Offset, p.name, t})
		}
	}
	if r.One >= 0 {
		fields = append(fields, field{r.One, "mgo_one", m.tF32()})
	}
	if r.Uniform >= 0 {
		slices.SortFunc(fields, func(a, b field) int { return a.off - b.off })
		st := m.id()
		var ts []any
		for i, f := range fields {
			ts = append(ts, f.t)
			s.members[f.name] = i
			m.decos.add(opMemberDecorate, 0, 0, st, spvLit(i), spvLit(spvDecoOffset), spvLit(f.off))
		}
		m.globals.add(opTypeStruct, 0, st, ts...)
		m.decos.add(opDecorate, 0, 0, st, spvLit(spvDecoBlock))
		s.uni = m.id()
		m.globals.add(opVariable, m.ptr(spvUniform, st), s.uni, spvLit(spvUniform))
		m.decos.add(opDecorate, 0, 0, s.uni, spvLit(spvDecoSet), spvLit(0))
		m.decos.add(opDecorate, 0, 0, s.uni, spvLit(spvDecoBinding), spvLit(r.Uniform))
		m.name(s.uni, "mgo_u")
		s.globals = append(s.globals, s.uni)
	}
	if r.Err >= 0 {
		st := m.id()
		m.globals.add(opTypeStruct, 0, st, u)
		m.decos.add(opDecorate, 0, 0, st, spvLit(spvDecoBlock))
		m.decos.add(opMemberDecorate, 0, 0, st, spvLit(0), spvLit(spvDecoOffset), spvLit(0))
		s.errVar = m.id()
		m.globals.add(opVariable, m.ptr(spvStorage, st), s.errVar, spvLit(spvStorage))
		m.decos.add(opDecorate, 0, 0, s.errVar, spvLit(spvDecoSet), spvLit(0))
		m.decos.add(opDecorate, 0, 0, s.errVar, spvLit(spvDecoBinding), spvLit(r.Err))
		m.name(s.errVar, "mgo_err")
		s.globals = append(s.globals, s.errVar)
	}
}

// op appends an instruction with a result of type t to the current block.
func (s *spvGen) op(op uint16, t spvID, args ...any) spvID {
	id := s.m.id()
	s.f.body.add(op, t, id, args...)
	return id
}

// fop is op for a float operation: NoContraction keeps Go's rounding.
func (s *spvGen) fop(op uint16, args ...any) spvID {
	id := s.op(op, s.m.tF32(), args...)
	s.m.decos.add(opDecorate, 0, 0, id, spvLit(spvDecoNoContr))
	return id
}

func (s *spvGen) ext(t spvID, inst uint32, args ...any) spvID {
	return s.op(opExtInst, t, append([]any{s.m.glsl, spvLit(inst)}, args...)...)
}

func (s *spvGen) label(id spvID) {
	s.f.body.add(opLabel, 0, id)
	s.f.label, s.f.open = id, true
}

func (s *spvGen) branch(to spvID) {
	s.f.body.add(opBranch, 0, 0, to)
	s.f.open = false
}

// fail records check site in the error word when cond is false, and
// returns nothing: the caller selects a safe value.
func (s *spvGen) failUnless(ok spvID, site int) {
	m := s.m
	fail, merge := m.id(), m.id()
	s.f.body.add(opSelectionMerge, 0, 0, merge, spvLit(0))
	s.f.body.add(opBranchConditional, 0, 0, ok, merge, fail)
	s.label(fail)
	u := m.tInt(false)
	p := s.op(opAccessChain, m.ptr(spvStorage, u), s.errVar, m.constU(0))
	s.op(opAtomicUMax, u, p, m.constU(1), m.constU(0), m.constU(uint32(site)))
	s.branch(merge)
	s.label(merge)
}

// checked is index i (a u32) checked against n: 0 when out of range.
func (s *spvGen) checked(i, n kExpr, site int) spvID {
	m := s.m
	iv, _ := s.expr(i, kU32)
	nv, _ := s.expr(n, kU32)
	ok := s.op(opULessThan, m.tBool(), iv, nv)
	s.failUnless(ok, site)
	return s.op(opSelect, m.tInt(false), ok, iv, m.constU(0))
}

// place is a pointer to the variable or element e.
func (s *spvGen) place(e kExpr) (spvID, kType, uint32) {
	m := s.m
	switch e := e.(type) {
	case kParen:
		return s.place(e.x)
	case kVar:
		if v, ok := s.vars[e.name]; ok {
			return v.ptr, v.t, v.class
		}
		if l, ok := s.lets[e.name]; ok { // a constant array: give it a variable
			v := s.local(e.name, l.t)
			s.f.body.add(opStore, 0, 0, v, l.id)
			return v, l.t, spvFunction
		}
	case kIndex:
		if sl, ok := e.x.(kSlice); ok {
			idx := s.checked(e.i, e.n, e.check)
			t := kType{scalar: sl.p.t}
			return s.op(opAccessChain, m.ptr(spvStorage, m.scalar(t.scalar)), s.slices[sl.p], m.constU(0), idx), t, spvStorage
		}
		base, bt, class := s.place(e.x)
		var idx spvID
		if e.konst != "" {
			n, _ := strconv.ParseUint(e.konst, 10, 32)
			idx = m.constU(uint32(n))
		} else {
			idx = s.checked(e.i, e.n, e.check)
		}
		t := kType{scalar: bt.scalar, dims: bt.dims[1:]}
		return s.op(opAccessChain, m.ptr(class, m.typ(t)), base, idx), t, class
	}
	panic(fmt.Sprintf("spirv: place %T", e))
}

// local is a new Function variable of type t.
func (s *spvGen) local(name string, t kType) spvID {
	m := s.m
	v := m.id()
	s.f.vars.add(opVariable, m.ptr(spvFunction, m.typ(t)), v, spvLit(spvFunction))
	m.name(v, name)
	s.vars[name] = spvVar{v, t, spvFunction}
	return v
}

// lit is the constant l, of type want when l is untyped.
func (s *spvGen) lit(l kLit, want kScalar) (spvID, kType) {
	t := l.t
	if t == kNone {
		t = want
	}
	if t == kNone {
		switch l.v.Kind() {
		case constant.Float:
			t = kF32
		case constant.Bool:
			t = kBool
		default:
			t = kI32
		}
	}
	var bits uint32
	switch t {
	case kBool:
		if constant.BoolVal(l.v) {
			bits = 1
		}
	case kF32:
		f, _ := constant.Float64Val(constant.ToFloat(l.v))
		bits = math.Float32bits(float32(f))
	case kU32:
		x, _ := constant.Uint64Val(constant.ToInt(l.v))
		bits = uint32(x)
	case kU64:
		x, _ := constant.Uint64Val(constant.ToInt(l.v))
		return s.m.constU64(x), kType{scalar: t}
	default:
		x, _ := constant.Int64Val(constant.ToInt(l.v))
		bits = uint32(int32(x))
	}
	return s.m.constOf(t, bits), kType{scalar: t}
}

var spvThread = map[string]uint32{"Global": 28, "Local": 27, "Group": 26, "Grid": 24}

// expr is the value of e; want is the type of an untyped constant.
func (s *spvGen) expr(e kExpr, want kScalar) (spvID, kType) {
	m := s.m
	u := m.tInt(false)
	switch e := e.(type) {
	case kLit:
		return s.lit(e, want)
	case kU32Lit:
		return m.constU(uint32(e.n)), kType{scalar: kU32}
	case kParen:
		return s.expr(e.x, want)
	case kParam:
		t := e.p.t
		ft := u
		if t != kBool {
			ft = m.scalar(t)
		}
		p := s.op(opAccessChain, m.ptr(spvUniform, ft), s.uni, m.constU(uint32(s.members[e.p.name])))
		v := s.op(opLoad, ft, p)
		if t == kBool {
			v = s.op(opINotEqual, m.tBool(), v, m.constU(0))
		}
		return v, kType{scalar: t}
	case kLen:
		p := s.op(opAccessChain, m.ptr(spvUniform, u), s.uni, m.constU(uint32(s.members[e.p.name+"_len"])))
		return s.op(opLoad, u, p), kType{scalar: kU32}
	case kVar:
		if l, ok := s.lets[e.name]; ok {
			return l.id, l.t
		}
		v, ok := s.vars[e.name]
		if !ok {
			panic("spirv: no variable " + e.name)
		}
		return s.op(opLoad, m.typ(v.t), v.ptr), v.t
	case kThread:
		c := spvLit(e.c[0] - 'x')
		if e.which == "GroupSize" {
			return s.op(opCompositeExtract, u, s.wsize, c), kType{scalar: kU32}
		}
		v := m.once("builtin "+e.which, func(id spvID) {
			m.globals.add(opVariable, m.ptr(spvInput, m.tVec3u()), id, spvLit(spvInput))
			m.decos.add(opDecorate, 0, 0, id, spvLit(spvDecoBuiltIn), spvLit(spvThread[e.which]))
			m.name(id, "mgo_"+e.which)
			s.globals = append(s.globals, id)
		})
		vec := s.op(opLoad, m.tVec3u(), v)
		return s.op(opCompositeExtract, u, vec, c), kType{scalar: kU32}
	case kIndex:
		p, t, _ := s.place(e)
		return s.op(opLoad, m.typ(t), p), t
	case kBitcastU32:
		x, _ := s.expr(e.x, kI32)
		return s.op(opBitcast, u, x), kType{scalar: kU32}
	case kBitsF32:
		x, _ := s.expr(e.x, kF32)
		return s.op(opBitcast, u, x), kType{scalar: kU32}
	case kFromBits:
		x, _ := s.expr(e.x, kU32)
		return s.op(opBitcast, m.tF32(), x), kType{scalar: kF32}
	case kCall:
		args := []any{s.libs[e.name]}
		for _, a := range e.args {
			x, _ := s.expr(a, kNone)
			args = append(args, x)
		}
		return s.op(opFunctionCall, m.scalar(e.t), args...), kType{scalar: e.t}
	case kUnary:
		x, t := s.expr(e.x, e.t)
		switch e.op {
		case token.SUB:
			if t.scalar == kF32 {
				return s.fop(opFNegate, x), t
			}
			if t.scalar == kU64 {
				return s.binop64(token.SUB, m.constU64(0), x)
			}
			return s.op(opSNegate, m.scalar(t.scalar), x), t
		case token.NOT:
			return s.op(opLogicalNot, m.tBool(), x), t
		}
		return s.op(opNot, m.scalar(t.scalar), x), t
	case kBinary:
		return s.binary(e, want)
	case kDiv:
		return s.div(e)
	case kShift:
		return s.shift(e)
	case kConvert:
		if l, ok := e.x.(kLit); ok && l.t == kNone {
			return s.lit(l, e.to.scalar)
		}
		x, ft := s.expr(e.x, e.to.scalar)
		return s.convert(x, ft.scalar, e.to.scalar), e.to
	case kMinMax:
		t := want
		for _, a := range e.args {
			if l, ok := a.(kLit); !ok || l.t != kNone {
				_, at := s.peekType(a)
				if at != kNone {
					t = at
					break
				}
			}
		}
		inst := map[kScalar][2]uint32{kF32: {glslFMin, glslFMax}, kU32: {glslUMin, glslUMax}, kI32: {glslSMin, glslSMax}}[t]
		k := inst[0]
		if e.max {
			k = inst[1]
		}
		r, _ := s.expr(e.args[0], t)
		for _, a := range e.args[1:] {
			y, _ := s.expr(a, t)
			r = s.ext(m.scalar(t), k, r, y)
		}
		return r, kType{scalar: t}
	case kMath:
		var args []any
		for _, a := range e.args {
			x, _ := s.expr(a, kF32)
			args = append(args, x)
		}
		f := m.tF32()
		if e.name == "sqrt" {
			return s.op(opFunctionCall, f, append([]any{s.fsqrtFn()}, args...)...), kType{scalar: kF32}
		}
		inst := map[string]uint32{"abs": glslFAbs, "floor": glslFloor, "ceil": glslCeil, "sin": glslSin, "cos": glslCos,
			"exp": glslExp, "log": glslLog, "tanh": glslTanh, "pow": glslPow}[e.name]
		return s.ext(f, inst, args...), kType{scalar: kF32}
	case kAtomic:
		return s.atomic(e)
	}
	panic(fmt.Sprintf("spirv: expression %T", e))
}

// peekType is the scalar type of e without code, or kNone when it needs
// the code (the caller then uses its own type).
func (s *spvGen) peekType(e kExpr) (bool, kScalar) {
	switch e := e.(type) {
	case kLit:
		return true, e.t
	case kU32Lit, kLen, kThread, kBitcastU32:
		return true, kU32
	case kParam:
		return true, e.p.t
	case kVar:
		if l, ok := s.lets[e.name]; ok {
			return true, l.t.scalar
		}
		if v, ok := s.vars[e.name]; ok {
			return true, v.t.scalar
		}
	case kParen:
		return s.peekType(e.x)
	case kIndex:
		return s.peekType(e.x)
	case kSlice:
		return true, e.p.t
	case kUnary:
		return true, e.t
	case kBinary:
		switch e.op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ, token.LAND, token.LOR:
			return true, kBool
		}
		return true, e.t
	case kDiv:
		return true, e.t
	case kShift:
		return true, e.t
	case kConvert:
		return true, e.to.scalar
	case kMath, kFromBits:
		return true, kF32
	case kBitsF32:
		return true, kU32
	case kCall:
		return true, e.t
	}
	return false, kNone
}

func (s *spvGen) convert(x spvID, from, to kScalar) spvID {
	m := s.m
	if from == to || from == kNone {
		return x
	}
	t := m.scalar(to)
	switch {
	case from == kF32 && to == kI32:
		return s.op(opConvertFToS, t, x)
	case from == kF32 && to == kU32:
		return s.op(opConvertFToU, t, x)
	case from == kI32 && to == kF32:
		return s.op(opConvertSToF, t, x)
	case from == kU32 && to == kF32:
		return s.op(opConvertUToF, t, x)
	case from == kI32 && to == kU64: // sign extension, as Go converts
		u := m.tInt(false)
		return s.pair(s.op(opBitcast, u, x), s.op(opBitcast, u, s.op(opShiftRightArithmetic, m.tInt(true), x, m.constU(31))))
	case from == kU32 && to == kU64:
		return s.pair(x, m.constU(0))
	case from == kU64 && to == kU32:
		return s.word(x, 0)
	case from == kU64 && to == kI32:
		return s.op(opBitcast, t, s.word(x, 0))
	case from == kU64, to == kU64:
		panic("spirv: conversion from " + from.name() + " to " + to.name())
	}
	return s.op(opBitcast, t, x)
}

func (s *spvGen) binary(e kBinary, want kScalar) (spvID, kType) {
	m := s.m
	b := kType{scalar: kBool}
	if e.op == token.LAND || e.op == token.LOR {
		x, _ := s.expr(e.x, kBool)
		from := s.f.label
		rhs, merge := m.id(), m.id()
		s.f.body.add(opSelectionMerge, 0, 0, merge, spvLit(0))
		short := m.constBool(e.op == token.LOR)
		if e.op == token.LAND {
			s.f.body.add(opBranchConditional, 0, 0, x, rhs, merge)
		} else {
			s.f.body.add(opBranchConditional, 0, 0, x, merge, rhs)
		}
		s.label(rhs)
		y, _ := s.expr(e.y, kBool)
		yEnd := s.f.label
		s.branch(merge)
		s.label(merge)
		return s.op(opPhi, m.tBool(), short, from, y, yEnd), b
	}
	t := e.t
	if t == kNone {
		if _, pt := s.peekType(e.x); pt != kNone {
			t = pt
		} else if _, pt := s.peekType(e.y); pt != kNone {
			t = pt
		} else {
			t = want
		}
	}
	x, xt := s.expr(e.x, t)
	if t == kNone {
		t = xt.scalar
	}
	y, _ := s.expr(e.y, t)
	if e.f32 && e.op == token.QUO {
		return s.op(opFunctionCall, m.tF32(), s.fdivFn(), x, y), kType{scalar: kF32}
	}
	return s.binop(e.op, t, x, y)
}

// binop is x op y for operands of type t.
func (s *spvGen) binop(op token.Token, t kScalar, x, y spvID) (spvID, kType) {
	m := s.m
	b := m.tBool()
	bt := kType{scalar: kBool}
	ty := m.scalar(t)
	if t == kF32 {
		fops := map[token.Token]uint16{token.ADD: opFAdd, token.SUB: opFSub, token.MUL: opFMul, token.QUO: opFDiv}
		if o, ok := fops[op]; ok {
			return s.fop(o, x, y), kType{scalar: t}
		}
		cmp := map[token.Token]uint16{token.EQL: opFOrdEqual, token.NEQ: opFUnordNotEqual, token.LSS: opFOrdLessThan,
			token.LEQ: opFOrdLessThanEqual, token.GTR: opFOrdGreaterThan, token.GEQ: opFOrdGreaterThanEqual}
		return s.op(cmp[op], b, x, y), bt
	}
	if t == kBool {
		bops := map[token.Token]uint16{token.EQL: opLogicalEqual, token.NEQ: opLogicalNotEqual, token.AND: opLogicalAnd, token.OR: opLogicalOr}
		return s.op(bops[op], b, x, y), bt
	}
	if t == kU64 {
		return s.binop64(op, x, y)
	}
	signed := t == kI32
	switch op {
	case token.ADD:
		return s.op(opIAdd, ty, x, y), kType{scalar: t}
	case token.SUB:
		return s.op(opISub, ty, x, y), kType{scalar: t}
	case token.MUL:
		return s.op(opIMul, ty, x, y), kType{scalar: t}
	case token.AND:
		return s.op(opBitwiseAnd, ty, x, y), kType{scalar: t}
	case token.OR:
		return s.op(opBitwiseOr, ty, x, y), kType{scalar: t}
	case token.XOR:
		return s.op(opBitwiseXor, ty, x, y), kType{scalar: t}
	case token.AND_NOT:
		return s.op(opBitwiseAnd, ty, x, s.op(opNot, ty, y)), kType{scalar: t}
	case token.QUO: // a constant divisor other than 0 and -1 (kDiv otherwise)
		if signed {
			return s.op(opSDiv, ty, x, y), kType{scalar: t}
		}
		return s.op(opUDiv, ty, x, y), kType{scalar: t}
	case token.REM:
		if signed {
			return s.srem(ty, x, y), kType{scalar: t}
		}
		return s.op(opUMod, ty, x, y), kType{scalar: t}
	case token.EQL:
		return s.op(opIEqual, b, x, y), bt
	case token.NEQ:
		return s.op(opINotEqual, b, x, y), bt
	}
	cmp := map[token.Token][2]uint16{token.LSS: {opULessThan, opSLessThan}, token.LEQ: {opULessThanEqual, opSLessThanEqual},
		token.GTR: {opUGreaterThan, opSGreaterThan}, token.GEQ: {opUGreaterThanEqual, opSGreaterThanEqual}}
	c, ok := cmp[op]
	if !ok {
		panic("spirv: operator " + op.String())
	}
	if signed {
		return s.op(c[1], b, x, y), bt
	}
	return s.op(c[0], b, x, y), bt
}

// div is a checked integer division: 0 and a recorded check when y is 0,
// and -x (wrapping) for y == -1, as in Go.
func (s *spvGen) div(e kDiv) (spvID, kType) {
	m := s.m
	t := m.scalar(e.t)
	x, _ := s.expr(e.x, e.t)
	y, _ := s.expr(e.y, e.t)
	zero, one := m.constOf(e.t, 0), m.constOf(e.t, 1)
	isZero := s.op(opIEqual, m.tBool(), y, zero)
	s.failUnless(s.op(opLogicalNot, m.tBool(), isZero), e.check)
	var r spvID
	if e.t == kI32 {
		m1 := s.op(opIEqual, m.tBool(), y, m.constI(-1))
		safe := s.op(opSelect, t, s.op(opLogicalOr, m.tBool(), isZero, m1), one, y)
		if e.rem {
			r = s.op(opSelect, t, m1, zero, s.srem(t, x, safe))
		} else {
			r = s.op(opSelect, t, m1, s.op(opSNegate, t, x), s.op(opSDiv, t, x, safe))
		}
	} else {
		safe := s.op(opSelect, t, isZero, one, y)
		o := uint16(opUDiv)
		if e.rem {
			o = opUMod
		}
		r = s.op(o, t, x, safe)
	}
	return s.op(opSelect, t, isZero, zero, r), kType{scalar: e.t}
}

// srem is the int32 remainder x % y for y not 0 and not -1: x - (x/y)*y,
// which is Go's definition. OpSRem gives the same in the specification, but
// NVIDIA's Vulkan driver returns wrong results for it when an operand is
// negative (the parity corpus catches this on NVIDIA).
func (s *spvGen) srem(t, x, y spvID) spvID {
	q := s.op(opSDiv, t, x, y)
	return s.op(opISub, t, x, s.op(opIMul, t, q, y))
}

// shift is x << n or x >> n with Go's result for counts of 32 or more.
func (s *spvGen) shift(e kShift) (spvID, kType) {
	m := s.m
	t := m.scalar(e.t)
	u := m.tInt(false)
	x, _ := s.expr(e.x, e.t)
	o := uint16(opShiftLeftLogical)
	if e.right {
		o = opShiftRightLogical
		if e.t == kI32 {
			o = opShiftRightArithmetic
		}
	}
	if e.k >= 0 {
		if e.t == kU64 {
			return s.shift64(x, m.constU(uint32(e.k)), e.right), kType{scalar: e.t}
		}
		return s.op(o, t, x, m.constU(uint32(e.k))), kType{scalar: e.t}
	}
	width := uint32(32)
	if e.t == kU64 {
		width = 64
	}
	n, nt := s.expr(e.n, kU32)
	switch nt.scalar {
	case kU64: // 2^32 or more is a count of the width or more
		big := s.op(opLogicalNot, m.tBool(), s.less64(n, m.constU64(uint64(width))))
		n = s.op(opSelect, u, big, m.constU(width), s.word(n, 0))
	case kU32:
	default:
		n = s.op(opBitcast, u, n)
	}
	c := s.ext(u, glslUMin, n, m.constU(width-1))
	var r spvID
	if e.t == kU64 {
		r = s.shift64(x, c, e.right)
	} else {
		r = s.op(o, t, x, c)
	}
	if e.right && e.t == kI32 {
		return r, kType{scalar: e.t}
	}
	zero := m.constOf(e.t, 0)
	if e.t == kU64 {
		zero = m.constU64(0)
	}
	big := s.op(opUGreaterThanEqual, m.tBool(), n, m.constU(width))
	return s.op(opSelect, t, big, zero, r), kType{scalar: e.t}
}

func (s *spvGen) atomic(e kAtomic) (spvID, kType) {
	m := s.m
	p, _, _ := s.place(e.x)
	t := m.scalar(e.p.t)
	var args []spvID
	for _, a := range e.args {
		v, _ := s.expr(a, e.p.t)
		args = append(args, v)
	}
	scope, sem := m.constU(1), m.constU(0) // Device, Relaxed
	rt := kType{scalar: e.p.t}
	signed := e.p.t == kI32
	switch e.op {
	case "load":
		return s.op(opAtomicLoad, t, p, scope, sem), rt
	case "store":
		s.f.body.add(opAtomicStore, 0, 0, p, scope, sem, args[0])
		return 0, kType{}
	case "cas":
		old := s.op(opAtomicCompareExchange, t, p, scope, sem, sem, args[1], args[0])
		return s.op(opIEqual, m.tBool(), old, args[0]), kType{scalar: kBool}
	}
	o := map[string]uint16{"add": opAtomicIAdd, "swap": opAtomicExchange, "and": opAtomicAnd, "or": opAtomicOr, "xor": opAtomicXor,
		"min": opAtomicUMin, "max": opAtomicUMax}[e.op]
	if signed && e.op == "min" {
		o = opAtomicSMin
	}
	if signed && e.op == "max" {
		o = opAtomicSMax
	}
	return s.op(o, t, p, scope, sem, args[0]), rt
}

func (s *spvGen) block(list []kStmt) {
	for _, st := range list {
		if !s.f.open {
			return // after a return, break or continue
		}
		s.stmt(st)
	}
}

func (s *spvGen) stmt(st kStmt) {
	m := s.m
	switch st := st.(type) {
	case kVarDecl:
		v, ok := s.vars[st.name]
		if !ok {
			v.ptr = s.local(st.name, st.t)
		}
		var x spvID
		if st.init == nil {
			x = m.null(m.typ(st.t))
		} else {
			x, _ = s.expr(st.init, st.t.scalar)
		}
		s.f.body.add(opStore, 0, 0, v.ptr, x)
	case kLet:
		x, t := s.expr(st.x, kNone)
		s.lets[st.name] = spvValue{x, t}
	case kDiscard:
		s.expr(st.x, kNone)
	case kAssign:
		p, t, _ := s.place(st.l)
		x, _ := s.expr(st.r, t.scalar)
		s.f.body.add(opStore, 0, 0, p, x)
	case kOpAssign:
		p, t, _ := s.place(st.l)
		cur := s.op(opLoad, m.typ(t), p)
		y, _ := s.expr(st.r, t.scalar)
		op := map[string]token.Token{"+": token.ADD, "-": token.SUB, "*": token.MUL, "&": token.AND, "|": token.OR,
			"^": token.XOR, "&^": token.AND_NOT}[st.op]
		x, _ := s.binop(op, t.scalar, cur, y)
		s.f.body.add(opStore, 0, 0, p, x)
	case kBlock:
		s.block(st.list)
	case kIf:
		c, _ := s.expr(st.cond, kBool)
		then, merge := m.id(), m.id()
		els := merge
		if st.els != nil {
			els = m.id()
		}
		s.f.body.add(opSelectionMerge, 0, 0, merge, spvLit(0))
		s.f.body.add(opBranchConditional, 0, 0, c, then, els)
		reached := st.els == nil
		s.label(then)
		s.block(st.then)
		if s.f.open {
			s.branch(merge)
			reached = true
		}
		if st.els != nil {
			s.label(els)
			s.stmt(st.els)
			if s.f.open {
				s.branch(merge)
				reached = true
			}
		}
		s.label(merge)
		if !reached {
			s.f.body.add(opUnreachable, 0, 0)
			s.f.open = false
		}
	case kLoop:
		header, body, cont, merge := m.id(), m.id(), m.id(), m.id()
		l := &spvLoop{merge: merge, cont: cont}
		s.branch(header)
		s.label(header)
		s.f.body.add(opLoopMerge, 0, 0, merge, cont, spvLit(0))
		if st.cond != nil {
			check := m.id()
			s.branch(check)
			s.label(check)
			c, _ := s.expr(st.cond, kBool)
			s.f.body.add(opBranchConditional, 0, 0, c, body, merge)
			l.broke = true
		} else {
			s.branch(body)
		}
		s.label(body)
		s.loops = append(s.loops, l)
		s.block(st.body)
		if s.f.open {
			s.branch(cont)
		}
		s.label(cont)
		s.block(st.cont)
		s.loops = s.loops[:len(s.loops)-1]
		s.branch(header)
		s.label(merge)
		if !l.broke {
			s.f.body.add(opUnreachable, 0, 0)
			s.f.open = false
		}
	case kBreak:
		l := s.loops[len(s.loops)-1]
		l.broke = true
		s.branch(l.merge)
	case kContinue:
		s.branch(s.loops[len(s.loops)-1].cont)
	case kReturn:
		if st.x != nil {
			x, _ := s.expr(st.x, kNone)
			s.f.body.add(opReturnValue, 0, 0, x)
		} else {
			s.f.body.add(opReturn, 0, 0)
		}
		s.f.open = false
	case kBarrier:
		w := m.constU(2) // Workgroup
		s.f.body.add(opControlBarrier, 0, 0, w, w, m.constU(0x108))
	default:
		panic(fmt.Sprintf("spirv: statement %T", st))
	}
}

// helper writes a function with params of types ps and result type ret;
// body returns the result from the parameter ids.
func (s *spvGen) helper(name string, ret spvID, ps []spvID, body func(args []spvID) spvID) spvID {
	m := s.m
	fn := m.id()
	m.name(fn, name)
	saved := s.f
	s.f = &spvFunc{}
	var head spvSection
	head.add(opFunction, ret, fn, spvLit(0), m.tFunc(ret, ps...))
	var args []spvID
	for _, p := range ps {
		a := m.id()
		head.add(opFunctionParameter, p, a)
		args = append(args, a)
	}
	entry := m.id()
	head.add(opLabel, 0, entry)
	s.f.label, s.f.open = entry, true
	r := body(args)
	s.f.body.add(opReturnValue, 0, 0, r)
	sec := append(head, s.f.vars...)
	sec = append(sec, s.f.body...)
	sec.add(opFunctionEnd, 0, 0)
	m.funcs = append(m.funcs, sec...)
	s.f = saved
	return fn
}

// fdivFn is mgo_fdiv of the WGSL printer (mgoFdiv) with the steps of its
// loop unrolled into selects.
func (s *spvGen) fdivFn() spvID {
	if s.fdiv != 0 {
		return s.fdiv
	}
	m := s.m
	f, u, i, b := m.tF32(), m.tInt(false), m.tInt(true), m.tBool()
	U, I := m.constU, m.constI
	s.fdiv = s.helper("mgo_fdiv", f, []spvID{f, f}, func(a []spvID) spvID {
		x, y := a[0], a[1]
		bx, by := s.op(opBitcast, u, x), s.op(opBitcast, u, y)
		ex := s.op(opBitwiseAnd, u, s.op(opShiftRightLogical, u, bx, U(23)), U(255))
		ey := s.op(opBitwiseAnd, u, s.op(opShiftRightLogical, u, by, U(23)), U(255))
		mx := s.op(opBitwiseOr, u, s.op(opBitwiseAnd, u, bx, U(0x7fffff)), U(0x800000))
		my := s.op(opBitwiseOr, u, s.op(opBitwiseAnd, u, by, U(0x7fffff)), U(0x800000))
		sh := s.op(opSelect, u, s.op(opUGreaterThanEqual, b, mx, my), U(23), U(24))
		est := s.fop(opFDiv, s.op(opConvertUToF, f, mx), s.op(opConvertUToF, f, my))
		q := s.op(opConvertFToU, u, s.ext(f, glslRoundEven, s.ext(f, glslLdexp, est, s.op(opBitcast, i, sh))))
		r := s.op(opBitcast, i, s.op(opISub, u, s.op(opShiftLeftLogical, u, mx, sh), s.op(opIMul, u, q, my)))
		myi := s.op(opBitcast, i, my)
		for range 4 {
			neg := s.op(opSLessThan, b, r, I(0))
			big := s.op(opSGreaterThanEqual, b, r, myi)
			q = s.op(opSelect, u, neg, s.op(opISub, u, q, U(1)), s.op(opSelect, u, big, s.op(opIAdd, u, q, U(1)), q))
			r = s.op(opSelect, i, neg, s.op(opIAdd, i, r, myi), s.op(opSelect, i, big, s.op(opISub, i, r, myi), r))
		}
		r2 := s.op(opIMul, i, I(2), r)
		odd := s.op(opIEqual, b, s.op(opBitwiseAnd, u, q, U(1)), U(1))
		up := s.op(opLogicalOr, b, s.op(opSGreaterThan, b, r2, myi), s.op(opLogicalAnd, b, s.op(opIEqual, b, r2, myi), odd))
		q = s.op(opSelect, u, up, s.op(opIAdd, u, q, U(1)), q)
		e := s.op(opISub, i, s.op(opISub, i, s.op(opBitcast, i, ex), s.op(opBitcast, i, ey)), s.op(opBitcast, i, sh))
		sign := s.op(opBitwiseAnd, u, s.op(opBitwiseXor, u, bx, by), U(0x80000000))
		v := s.op(opBitwiseOr, u, s.op(opBitcast, u, s.ext(f, glslLdexp, s.op(opConvertUToF, f, q), e)), sign)
		ok := s.op(opLogicalAnd, b,
			s.op(opLogicalAnd, b, s.op(opULessThan, b, s.op(opISub, u, ex, U(1)), U(254)), s.op(opULessThan, b, s.op(opISub, u, ey, U(1)), U(254))),
			s.op(opLogicalAnd, b, s.op(opSGreaterThanEqual, b, e, I(-149)), s.op(opSLessThanEqual, b, e, I(104))))
		return s.op(opSelect, f, ok, s.op(opBitcast, f, v), s.fop(opFDiv, x, y))
	})
	return s.fdiv
}

// fsqrtFn is mgo_fsqrt of the WGSL printer (mgoFsqrt) with the steps of
// its loop unrolled into selects.
func (s *spvGen) fsqrtFn() spvID {
	if s.fsqrt != 0 {
		return s.fsqrt
	}
	m := s.m
	f, u, i, b := m.tF32(), m.tInt(false), m.tInt(true), m.tBool()
	U, I := m.constU, m.constI
	s.fsqrt = s.helper("mgo_fsqrt", f, []spvID{f}, func(a []spvID) spvID {
		x := a[0]
		bx := s.op(opBitcast, u, x)
		ex := s.op(opBitwiseAnd, u, s.op(opShiftRightLogical, u, bx, U(23)), U(255))
		frac := s.op(opBitwiseAnd, u, bx, U(0x7fffff))
		special := s.op(opLogicalOr, b,
			s.op(opLogicalOr, b, s.op(opIEqual, b, s.op(opBitwiseAnd, u, bx, U(0x7fffffff)), U(0)), s.op(opIEqual, b, bx, U(0x7f800000))),
			s.op(opLogicalAnd, b, s.op(opIEqual, b, ex, U(255)), s.op(opINotEqual, b, frac, U(0))))
		neg := s.op(opINotEqual, b, s.op(opShiftRightLogical, u, bx, U(31)), U(0))
		sub := s.op(opIEqual, b, ex, U(0))
		clz := s.op(opISub, u, U(31), s.ext(u, glslFindUMsb, frac))
		sft := s.op(opISub, u, clz, U(8))
		mm := s.op(opSelect, u, sub, s.op(opShiftLeftLogical, u, frac, sft), s.op(opBitwiseOr, u, frac, U(0x800000)))
		e := s.op(opSelect, i, sub, s.op(opISub, i, I(-149), s.op(opBitcast, i, sft)), s.op(opISub, i, s.op(opBitcast, i, ex), I(150)))
		odd := s.op(opINotEqual, b, s.op(opBitwiseAnd, i, e, I(1)), I(0))
		mm = s.op(opSelect, u, odd, s.op(opShiftLeftLogical, u, mm, U(1)), mm)
		e = s.op(opSelect, i, odd, s.op(opISub, i, e, I(1)), e)
		k := s.op(opSelect, u, s.op(opUGreaterThanEqual, b, mm, U(0x1000000)), U(22), U(24))
		root := s.ext(f, glslSqrt, s.op(opConvertUToF, f, mm))
		q := s.op(opConvertFToU, u, s.ext(f, glslLdexp, root, s.op(opBitcast, i, s.op(opShiftRightLogical, u, k, U(1)))))
		n := s.op(opShiftLeftLogical, u, mm, k)
		r := s.op(opBitcast, i, s.op(opISub, u, n, s.op(opIMul, u, q, q)))
		for range 4 {
			ng := s.op(opSLessThan, b, r, I(0))
			twoQ := s.op(opIMul, u, U(2), q)
			big := s.op(opSGreaterThan, b, r, s.op(opBitcast, i, twoQ))
			q1 := s.op(opISub, u, q, U(1))
			r1 := s.op(opIAdd, i, r, s.op(opBitcast, i, s.op(opIAdd, u, s.op(opIMul, u, U(2), q1), U(1))))
			r2 := s.op(opISub, i, r, s.op(opBitcast, i, s.op(opIAdd, u, twoQ, U(1))))
			q2 := s.op(opIAdd, u, q, U(1))
			q = s.op(opSelect, u, ng, q1, s.op(opSelect, u, big, q2, q))
			r = s.op(opSelect, i, ng, r1, s.op(opSelect, i, big, r2, r))
		}
		up := s.op(opSGreaterThan, b, r, s.op(opBitcast, i, q))
		q = s.op(opSelect, u, up, s.op(opIAdd, u, q, U(1)), q)
		res := s.ext(f, glslLdexp, s.op(opConvertUToF, f, q), s.op(opSDiv, i, s.op(opISub, i, e, s.op(opBitcast, i, k)), I(2)))
		nan := s.op(opBitcast, f, s.op(opBitwiseOr, u, s.op(opBitwiseAnd, u, bx, U(0x7fffffff)), U(0x7fc00000)))
		return s.op(opSelect, f, special, x, s.op(opSelect, f, neg, nan, res))
	})
	return s.fsqrt
}

// libFunc writes the kmath function l. Its parameters are values (lets);
// its body copies each to a variable first.
func (s *spvGen) libFunc(l *libFunc) {
	m := s.m
	fn := m.id()
	m.name(fn, l.name)
	s.libs[l.name] = fn
	saved, savedLets, savedVars, savedLoops := s.f, s.lets, s.vars, s.loops
	s.f, s.lets, s.vars, s.loops = &spvFunc{}, map[string]spvValue{}, map[string]spvVar{}, nil
	ret := m.scalar(l.ret)
	var ps []spvID
	for _, p := range l.params {
		ps = append(ps, m.scalar(p.t))
	}
	var head spvSection
	head.add(opFunction, ret, fn, spvLit(0), m.tFunc(ret, ps...))
	for _, p := range l.params {
		a := m.id()
		head.add(opFunctionParameter, m.scalar(p.t), a)
		m.textName[a] = p.name
		s.lets[p.name] = spvValue{a, kType{scalar: p.t}}
	}
	entry := m.id()
	head.add(opLabel, 0, entry)
	s.f.label, s.f.open = entry, true
	s.block(l.body)
	if s.f.open {
		s.f.body.add(opUnreachable, 0, 0) // Go ends each path with a return
	}
	sec := append(head, s.f.vars...)
	sec = append(sec, s.f.body...)
	sec.add(opFunctionEnd, 0, 0)
	m.funcs = append(m.funcs, sec...)
	s.f, s.lets, s.vars, s.loops = saved, savedLets, savedVars, savedLoops
}
