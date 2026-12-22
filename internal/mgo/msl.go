package mgo

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"strconv"
	"strings"
)

// The Metal Shading Language printer of the kernel IR (kir.go). MSL is C++14
// with Metal's types, so the Go semantics that C++ leaves undefined are
// spelled out: int32 +, -, * and unary minus wrap (they run on uint), a left
// shift of an int32 runs on uint, a shift by the width or more gives 0 or
// the sign, integer division by zero and an index out of range record the
// check in the error word (atomic max of 1 + its index in Pos), and
// MinInt32 / -1 is MinInt32. Local variables start at zero, and so do
// shared ones (each thread of the block zeroes a part, then the block waits).
// MSL has no goto, so a continue in a loop with a continuing part runs that
// part first.
//
// The bindings are those of the WGSL module: buffer(N) is binding N, and the
// uniform struct has the same 4-byte fields at the same offsets.

// metalBuild reports whether pkg's build runs kernels with Metal: the
// package gpu it imports has Metal true (gpu/metal_on.go, selected by the
// build tags). The type pass loads that package with the build's tags, so
// the answer follows the files the build compiles.
func metalBuild(pkg *types.Package) bool {
	if pkg == nil {
		return false
	}
	for _, imp := range pkg.Imports() {
		if imp.Path() == GPUPath {
			c, ok := imp.Scope().Lookup("Metal").(*types.Const)
			return ok && c.Val().Kind() == constant.Bool && constant.BoolVal(c.Val())
		}
	}
	return false
}

// msl is the MSL name of s.
func (s kScalar) msl() string {
	switch s {
	case kI32:
		return "int"
	case kU32:
		return "uint"
	case kF32:
		return "float"
	case kBool:
		return "bool"
	case kU64:
		return "ulong"
	}
	return ""
}

// msl is the MSL type of t.
func (t kType) msl() string {
	s := t.scalar.msl()
	for i := len(t.dims) - 1; i >= 0; i-- {
		s = fmt.Sprintf("array<%s, %d>", s, t.dims[i])
	}
	return s
}

// mslLit is the MSL literal of l.
func mslLit(l kLit) string {
	v := l.v
	switch l.t {
	case kNone:
		switch v.Kind() {
		case constant.Int:
			x, _ := constant.Int64Val(v)
			return strconv.FormatInt(x, 10)
		case constant.Float:
			f, _ := constant.Float64Val(v)
			lit := strconv.FormatFloat(float64(float32(f)), 'g', -1, 32)
			if !strings.ContainsAny(lit, ".e") {
				lit += ".0"
			}
			return lit + "f" // MSL has no double
		}
		return strconv.FormatBool(constant.BoolVal(v))
	case kBool:
		return strconv.FormatBool(constant.BoolVal(v))
	case kF32:
		f, _ := constant.Float64Val(constant.ToFloat(v))
		lit := strconv.FormatFloat(float64(float32(f)), 'g', -1, 32)
		if !strings.ContainsAny(lit, ".e") {
			lit += ".0"
		}
		return lit + "f"
	case kU32:
		x, _ := constant.Uint64Val(constant.ToInt(v))
		return strconv.FormatUint(x, 10) + "u"
	case kU64:
		x, _ := constant.Uint64Val(constant.ToInt(v))
		return fmt.Sprintf("%#xul", x)
	}
	x, _ := constant.Int64Val(constant.ToInt(v))
	if x == math.MinInt32 {
		return "(-2147483647 - 1)"
	}
	return strconv.FormatInt(x, 10)
}

// isLit reports whether e is the constant x.
func isLit(e kExpr, x int64) bool {
	l, ok := e.(kLit)
	if !ok || l.v.Kind() != constant.Int {
		return false
	}
	v, ok := constant.Int64Val(l.v)
	return ok && v == x
}

// wrapI32 is the int32 operation x op y on uint bits: Go's int32 arithmetic
// wraps, and C++ signed overflow is undefined.
func wrapI32(x, op, y string) string {
	return "as_type<int>(as_type<uint>(" + x + ") " + op + " as_type<uint>(" + y + "))"
}

// mslExpr is the MSL of e.
func mslExpr(e kExpr) string {
	switch e := e.(type) {
	case kLit:
		return mslLit(e)
	case kParam:
		if e.p.t == kBool {
			return "(mgo_u." + e.p.name + " != 0u)"
		}
		return "mgo_u." + e.p.name
	case kSlice:
		return e.p.name
	case kLen:
		return "mgo_u." + e.p.name + "_len"
	case kVar:
		return e.name
	case kThread:
		return wgslThread[e.which] + "." + e.c
	case kParen:
		return "(" + mslExpr(e.x) + ")"
	case kAtomic:
		args := []string{"&" + mslExpr(e.x)}
		for _, a := range e.args {
			args = append(args, mslExpr(a))
		}
		if e.op != "cas" {
			args = append(args, "memory_order_relaxed")
		}
		return mslAtomic[e.op] + "(" + strings.Join(args, ", ") + ")"
	case kIndex:
		if e.konst != "" {
			return fmt.Sprintf("%s[%s]", mslExpr(e.x), e.konst)
		}
		return fmt.Sprintf("%s[mgo_bc(%s, %s, %du, mgo_err)]", mslExpr(e.x), mslExpr(e.i), mslExpr(e.n), e.check)
	case kU32Lit:
		return strconv.FormatUint(e.n, 10) + "u"
	case kBitcastU32:
		return "as_type<uint>(" + mslExpr(e.x) + ")"
	case kBitsF32:
		return "as_type<uint>(" + mslExpr(e.x) + ")"
	case kFromBits:
		return "as_type<float>(" + mslExpr(e.x) + ")"
	case kCall:
		args := make([]string, len(e.args))
		for i, a := range e.args {
			args[i] = mslExpr(a)
		}
		return e.name + "(" + strings.Join(args, ", ") + ")"
	case kUnary:
		x := mslExpr(e.x)
		switch e.op {
		case token.SUB:
			switch {
			case e.t == kU64:
				return "(0ul - " + x + ")"
			case e.u32:
				return "(0u - " + x + ")"
			case e.t == kI32:
				return "(" + wrapI32("0", "-", x) + ")"
			}
			return "(-" + x + ")"
		case token.NOT:
			return "(!" + x + ")"
		}
		return "(~" + x + ")"
	case kBinary:
		x, y := mslExpr(e.x), mslExpr(e.y)
		switch {
		case e.op == token.AND_NOT:
			return "(" + x + " & (~" + y + "))"
		case e.t == kI32 && (e.op == token.ADD || e.op == token.SUB || e.op == token.MUL):
			return "(" + wrapI32(x, e.op.String(), y) + ")"
		case e.t == kI32 && e.op == token.QUO && isLit(e.y, -1):
			return "(" + wrapI32("0", "-", x) + ")" // MinInt32 / -1 is MinInt32
		case e.t == kI32 && e.op == token.REM && isLit(e.y, -1):
			return "0"
		case e.bare:
			return x + " " + e.op.String() + " " + y
		}
		return "(" + x + " " + e.op.String() + " " + y + ")"
	case kDiv:
		fn := "mgo_div_"
		if e.rem {
			fn = "mgo_rem_"
		}
		return fmt.Sprintf("%s%s(%s, %s, %du, mgo_err)", fn, e.t.wgsl(), mslExpr(e.x), mslExpr(e.y), e.check)
	case kShift:
		x := mslExpr(e.x)
		if e.k >= 0 {
			if e.right {
				return fmt.Sprintf("(%s >> %du)", x, e.k)
			}
			if e.t == kI32 {
				return "as_type<int>(as_type<uint>(" + x + ") << " + strconv.Itoa(e.k) + "u)"
			}
			return fmt.Sprintf("(%s << %du)", x, e.k)
		}
		cnt := "uint(" + mslExpr(e.n) + ")"
		if e.signed {
			cnt = "as_type<uint>(" + mslExpr(e.n) + ")"
		}
		if e.wide {
			cnt = "mgo_cnt64(" + mslExpr(e.n) + ")"
		}
		fn := "mgo_shl_"
		if e.right {
			fn = "mgo_shr_"
		}
		return fmt.Sprintf("%s%s(%s, %s)", fn, e.t.name(), x, cnt)
	case kConvert:
		if e.from == kU64 && e.to.scalar == kI32 {
			return "as_type<int>(uint(" + mslExpr(e.x) + "))"
		}
		return fmt.Sprintf("%s(%s)", e.to.msl(), mslExpr(e.x))
	case kMinMax:
		name := "min"
		if e.max {
			name = "max"
		}
		r := mslExpr(e.args[0])
		for _, a := range e.args[1:] {
			r = fmt.Sprintf("%s(%s, %s)", name, r, mslExpr(a))
		}
		return r
	case kMath:
		args := make([]string, len(e.args))
		for i, a := range e.args {
			args[i] = mslExpr(a)
		}
		name := e.name
		switch name {
		case "abs":
			name = "fabs"
		case "sqrt":
			// Metal may flush a subnormal input to 0 (mslHelpers).
			name = "mgo_fsqrt"
		case "sin", "cos", "exp", "log", "tanh", "pow":
			// The precise variants: the module may be compiled with fast
			// math on.
			name = "precise::" + name
		}
		return name + "(" + strings.Join(args, ", ") + ")"
	}
	panic(fmt.Sprintf("msl: expression %T", e))
}

// mslCond is the MSL of the condition e, without the outer parentheses of
// a comparison: clang warns on if ((a == b)).
func mslCond(e kExpr) string {
	for {
		p, ok := e.(kParen)
		if !ok {
			break
		}
		e = p.x
	}
	if b, ok := e.(kBinary); ok {
		b.bare = true
		return mslExpr(b)
	}
	return mslExpr(e)
}

// mslWriter prints the statements of a kernel body.
type mslWriter struct {
	b     strings.Builder
	depth int
	conts [][]kStmt // the continuing parts of the enclosing loops, innermost last
}

func (w *mslWriter) line(format string, args ...any) {
	w.b.WriteString(strings.Repeat("\t", w.depth+1))
	fmt.Fprintf(&w.b, format, args...)
	w.b.WriteByte('\n')
}

func (w *mslWriter) block(list []kStmt) {
	for _, s := range list {
		w.stmt(s)
	}
}

func (w *mslWriter) stmt(s kStmt) {
	switch s := s.(type) {
	case kVarDecl:
		if s.init == nil {
			w.line("%s %s = {};", s.t.msl(), s.name)
			return
		}
		w.line("%s %s = %s;", s.t.msl(), s.name, mslExpr(s.init))
	case kDiscard:
		w.line("(void)(%s);", mslExpr(s.x))
	case kAssign:
		w.line("%s = %s;", mslExpr(s.l), mslExpr(s.r))
	case kOpAssign:
		l, r := mslExpr(s.l), mslExpr(s.r)
		if s.t == kI32 && (s.op == "+" || s.op == "-" || s.op == "*") {
			w.line("%s = %s;", l, wrapI32(l, s.op, r))
			return
		}
		w.line("%s %s= %s;", l, s.op, r)
	case kLet:
		w.line("const auto %s = %s;", s.name, mslExpr(s.x))
	case kBlock:
		w.line("{")
		w.depth++
		w.block(s.list)
		w.depth--
		w.line("}")
	case kIf:
		w.line("if (%s) {", mslCond(s.cond))
		w.depth++
		w.block(s.then)
		w.depth--
		if s.els != nil {
			w.line("} else {")
			w.depth++
			w.stmt(s.els)
			w.depth--
		}
		w.line("}")
	case kLoop:
		w.line("for (;;) {")
		w.depth++
		if s.cond != nil {
			w.line("if (!(%s)) { break; }", mslCond(s.cond))
		}
		w.conts = append(w.conts, s.cont)
		w.block(s.body)
		w.conts = w.conts[:len(w.conts)-1]
		w.block(s.cont)
		w.depth--
		w.line("}")
	case kBreak:
		w.line("break;")
	case kContinue:
		if c := w.conts[len(w.conts)-1]; len(c) > 0 {
			w.line("{")
			w.depth++
			w.block(c)
			w.line("continue;")
			w.depth--
			w.line("}")
			return
		}
		w.line("continue;")
	case kReturn:
		if s.x != nil {
			w.line("return %s;", mslExpr(s.x))
			return
		}
		w.line("return;")
	case kBarrier:
		w.line("threadgroup_barrier(mem_flags::mem_threadgroup | mem_flags::mem_device);")
	default:
		panic(fmt.Sprintf("msl: statement %T", s))
	}
}

// mgoFsqrtMSL is mgo_fsqrt of the WGSL printer (mgoFsqrt) in MSL: Metal's
// precise sqrt is correctly rounded, but Metal may flush a subnormal input
// to 0, where Go gives a normal result.
const mgoFsqrtMSL = `float mgo_fsqrt(float x) {
	uint bx = as_type<uint>(x);
	uint ex = (bx >> 23) & 255u;
	if ((bx & 0x7fffffffu) == 0u || bx == 0x7f800000u || (ex == 255u && (bx & 0x7fffffu) != 0u)) {
		return x;
	}
	if ((bx >> 31) != 0u) {
		return as_type<float>((bx & 0x7fffffffu) | 0x7fc00000u);
	}
	uint m = bx & 0x7fffffu;
	int e = int(ex) - 150;
	if (ex == 0u) {
		uint s = clz(m) - 8u;
		m = m << s;
		e = -149 - int(s);
	} else {
		m = m | 0x800000u;
	}
	if ((e & 1) != 0) {
		m = m << 1;
		e -= 1;
	}
	uint k = m >= 0x1000000u ? 22u : 24u;
	uint q = uint(ldexp(precise::sqrt(float(m)), int(k / 2u)));
	uint n = m << k;
	int r = as_type<int>(n - q * q);
	for (uint i = 0u; i < 4u; i++) {
		if (r < 0) {
			q -= 1u;
			r += int(2u * q + 1u);
		} else if (r > int(2u * q)) {
			r -= int(2u * q + 1u);
			q += 1u;
		}
	}
	if (r > int(q)) {
		q += 1u;
	}
	return ldexp(float(q), (e - int(k)) / 2);
}
`

// mslAtomic is the MSL function of each kAtomic op. All but cas take the
// memory order last: relaxed, as in WGSL.
var mslAtomic = map[string]string{
	"load": "atomic_load_explicit", "store": "atomic_store_explicit", "add": "atomic_fetch_add_explicit",
	"swap": "atomic_exchange_explicit", "and": "atomic_fetch_and_explicit", "or": "atomic_fetch_or_explicit",
	"xor": "atomic_fetch_xor_explicit", "min": "atomic_fetch_min_explicit", "max": "atomic_fetch_max_explicit",
	"cas": "mgo_cas",
}

// mgoCasMSL is Go's CompareAndSwap: Metal's compare and exchange is weak
// and may fail spuriously, so it tries again while the old value is o.
const mgoCasMSL = `bool mgo_cas(device atomic_int* p, int o, int n) {
	for (;;) {
		int e = o;
		if (atomic_compare_exchange_weak_explicit(p, &e, n, memory_order_relaxed, memory_order_relaxed)) {
			return true;
		}
		if (e != o) {
			return false;
		}
	}
}
bool mgo_cas(device atomic_uint* p, uint o, uint n) {
	for (;;) {
		uint e = o;
		if (atomic_compare_exchange_weak_explicit(p, &e, n, memory_order_relaxed, memory_order_relaxed)) {
			return true;
		}
		if (e != o) {
			return false;
		}
	}
}
`

var mslHelpers = map[string]string{
	"mgo_cas":     mgoCasMSL,
	"mgo_fsqrt":   mgoFsqrtMSL,
	"mgo_fail":    "static void mgo_fail(uint site, device atomic_uint* mgo_err) {\n\tatomic_fetch_max_explicit(mgo_err, site, memory_order_relaxed);\n}\n",
	"mgo_bc":      "static uint mgo_bc(uint i, uint n, uint site, device atomic_uint* mgo_err) {\n\tif (i >= n) {\n\t\tmgo_fail(site, mgo_err);\n\t\treturn 0u;\n\t}\n\treturn i;\n}\n",
	"mgo_div_i32": "static int mgo_div_i32(int a, int b, uint site, device atomic_uint* mgo_err) {\n\tif (b == 0) {\n\t\tmgo_fail(site, mgo_err);\n\t\treturn 0;\n\t}\n\tif (b == -1) {\n\t\treturn as_type<int>(0u - as_type<uint>(a));\n\t}\n\treturn a / b;\n}\n",
	"mgo_rem_i32": "static int mgo_rem_i32(int a, int b, uint site, device atomic_uint* mgo_err) {\n\tif (b == 0) {\n\t\tmgo_fail(site, mgo_err);\n\t\treturn 0;\n\t}\n\tif (b == -1) {\n\t\treturn 0;\n\t}\n\treturn a % b;\n}\n",
	"mgo_div_u32": "static uint mgo_div_u32(uint a, uint b, uint site, device atomic_uint* mgo_err) {\n\tif (b == 0u) {\n\t\tmgo_fail(site, mgo_err);\n\t\treturn 0u;\n\t}\n\treturn a / b;\n}\n",
	"mgo_rem_u32": "static uint mgo_rem_u32(uint a, uint b, uint site, device atomic_uint* mgo_err) {\n\tif (b == 0u) {\n\t\tmgo_fail(site, mgo_err);\n\t\treturn 0u;\n\t}\n\treturn a % b;\n}\n",
	"mgo_shl_i32": "static int mgo_shl_i32(int a, uint s) {\n\treturn s >= 32u ? 0 : as_type<int>(as_type<uint>(a) << s);\n}\n",
	"mgo_shl_u32": "static uint mgo_shl_u32(uint a, uint s) {\n\treturn s >= 32u ? 0u : a << s;\n}\n",
	"mgo_shr_i32": "static int mgo_shr_i32(int a, uint s) {\n\treturn a >> min(s, 31u);\n}\n",
	"mgo_shr_u32": "static uint mgo_shr_u32(uint a, uint s) {\n\treturn s >= 32u ? 0u : a >> s;\n}\n",
	"mgo_shl_u64": "static ulong mgo_shl_u64(ulong a, uint s) {\n\treturn s >= 64u ? 0ul : a << s;\n}\n",
	"mgo_shr_u64": "static ulong mgo_shr_u64(ulong a, uint s) {\n\treturn s >= 64u ? 0ul : a >> s;\n}\n",
	"mgo_u64":     "static uint mgo_cnt64(ulong n) {\n\treturn n >= 64ul ? 64u : uint(n);\n}\n",
}

// mslModule is the kernel's MSL: the uniform struct, the helpers and the
// kernel function mgo_kernel, with the bindings of the WGSL module r.
func (g *kernelGen) mslModule(r *KernelResult) string {
	var b strings.Builder
	b.WriteString("// Kernel " + g.fn.Name.Name + ", written by marmot gen.\n")
	b.WriteString("#include <metal_stdlib>\nusing namespace metal;\n")
	// Go rounds each float operation; gc fuses a*b+c only where no explicit
	// conversion stands between them. Metal contracts by default, so turn
	// contraction off, as the CUDA path does (strict FP fusion).
	b.WriteString("#pragma METAL fp contract(off)\n")
	var uniform []string
	var params []string
	for i, p := range g.order {
		kp := r.Params[i]
		switch {
		case p.slice && p.used:
			q := "const device"
			if p.written {
				q = "device"
			}
			t := p.t.msl()
			if p.atomic {
				t = "atomic_" + t
			}
			params = append(params, fmt.Sprintf("%s %s* %s [[buffer(%d)]]", q, t, p.name, kp.Binding))
			if p.lenUsed {
				uniform = append(uniform, fmt.Sprintf("\tuint %s_len;\n", p.name))
			}
		case !p.slice && p.used:
			t := p.t.msl()
			if p.t == kBool {
				t = "uint"
			}
			uniform = append(uniform, fmt.Sprintf("\t%s %s;\n", t, p.name))
		}
	}
	if len(uniform) > 0 {
		b.WriteString("struct MgoParams {\n" + strings.Join(uniform, "") + "};\n")
		params = append(params, fmt.Sprintf("constant MgoParams& mgo_u [[buffer(%d)]]", r.Uniform))
	}
	if g.help["mgo_fail"] {
		params = append(params, fmt.Sprintf("device atomic_uint* mgo_err [[buffer(%d)]]", r.Err))
	}
	for _, name := range []string{"mgo_fail", "mgo_bc", "mgo_div_i32", "mgo_rem_i32", "mgo_div_u32", "mgo_rem_u32", "mgo_shl_i32", "mgo_shl_u32", "mgo_shr_i32", "mgo_shr_u32", "mgo_fsqrt", "mgo_cas", "mgo_u64", "mgo_shl_u64", "mgo_shr_u64"} {
		if g.help[name] {
			b.WriteString(mslHelpers[name])
		}
	}
	// The kmath functions, each callee before its callers.
	for _, l := range g.libs {
		var ps []string
		for _, p := range l.params {
			ps = append(ps, p.t.msl()+" "+p.name)
		}
		fmt.Fprintf(&b, "static %s %s(%s) {\n", l.ret.msl(), l.name, strings.Join(ps, ", "))
		w := &mslWriter{}
		w.block(l.body)
		b.WriteString(w.b.String())
		b.WriteString("}\n")
	}
	params = append(params, "uint3 mgo_gid [[thread_position_in_grid]]", "uint3 mgo_lid [[thread_position_in_threadgroup]]",
		"uint3 mgo_wid [[threadgroup_position_in_grid]]", "uint3 mgo_nwg [[threadgroups_per_grid]]", "uint3 mgo_wsize [[threads_per_threadgroup]]")
	b.WriteString("kernel void mgo_kernel(" + strings.Join(params, ", ") + ") {\n")
	if len(g.shared) > 0 {
		for _, s := range g.shared {
			fmt.Fprintf(&b, "\tthreadgroup %s %s;\n", s.t.msl(), s.name)
		}
		// Shared variables start at zero, as in Go and in WGSL.
		b.WriteString("\t{\n\t\tconst uint mgo_t = mgo_lid.x + mgo_wsize.x * (mgo_lid.y + mgo_wsize.y * mgo_lid.z);\n")
		b.WriteString("\t\tconst uint mgo_n = mgo_wsize.x * mgo_wsize.y * mgo_wsize.z;\n")
		for _, s := range g.shared {
			fmt.Fprintf(&b, "\t\tfor (uint i = mgo_t; i < sizeof(%s); i += mgo_n) {\n\t\t\t((threadgroup uchar*)&%s)[i] = 0;\n\t\t}\n", s.name, s.name)
		}
		b.WriteString("\t\tthreadgroup_barrier(mem_flags::mem_threadgroup);\n\t}\n")
	}
	w := &mslWriter{}
	w.block(g.body)
	b.WriteString(w.b.String())
	b.WriteString("}\n")
	return b.String()
}
