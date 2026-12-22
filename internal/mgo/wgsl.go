package mgo

import (
	"fmt"
	"go/constant"
	"go/token"
	"math"
	"strconv"
	"strings"
)

// The WGSL printer of the kernel IR (kir.go). Go semantics that WGSL lacks
// are kept by helper functions: an index out of range or an integer
// division by zero records the check that failed in the error word (the
// largest number of the checks that failed), which gpu.Launch turns into a
// panic; a shift by the width of the type or more gives 0 (or the sign) as
// in Go.

// wgsl is the WGSL name of s. WGSL has no 64-bit integers: a u64 is a
// vec2<u32>, its low word first, and the mgo_u64 helpers compute on it.
func (s kScalar) wgsl() string {
	switch s {
	case kI32:
		return "i32"
	case kU32:
		return "u32"
	case kF32:
		return "f32"
	case kBool:
		return "bool"
	case kU64:
		return "vec2<u32>"
	}
	return ""
}

// name is the short name of s in helper names: i32, u32, f32, bool, u64.
func (s kScalar) name() string {
	if s == kU64 {
		return "u64"
	}
	return s.wgsl()
}

// wgsl is the WGSL type of t.
func (t kType) wgsl() string {
	s := t.scalar.wgsl()
	for i := len(t.dims) - 1; i >= 0; i-- {
		s = fmt.Sprintf("array<%s, %d>", s, t.dims[i])
	}
	return s
}

// wgslLit is the WGSL literal of l.
func wgslLit(l kLit) string {
	v := l.v
	switch l.t {
	case kNone:
		switch v.Kind() {
		case constant.Int:
			x, _ := constant.Int64Val(v)
			return strconv.FormatInt(x, 10)
		case constant.Float:
			f, _ := constant.Float64Val(v)
			return strconv.FormatFloat(f, 'g', -1, 64)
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
		return wgslU64(x)
	}
	x, _ := constant.Int64Val(constant.ToInt(v))
	if x == math.MinInt32 {
		return "i32(-2147483648)"
	}
	return strconv.FormatInt(x, 10) + "i"
}

// wgslU64 is the WGSL value of the u64 constant x.
func wgslU64(x uint64) string {
	return fmt.Sprintf("vec2<u32>(%#xu, %#xu)", uint32(x), uint32(x>>32))
}

// wgslU64Ops are the mgo_u64 helpers of the u64 operators.
var wgslU64Ops = map[token.Token]string{token.ADD: "mgo_add64", token.SUB: "mgo_sub64", token.MUL: "mgo_mul64"}

// wgslCount is shift count n as a u32: an i32's bits, a u64 of 2^32 or more
// as 64 (a count of the width or more).
func wgslCount(n kExpr, signed, wide bool) string {
	switch {
	case signed:
		return "bitcast<u32>(" + wgslExpr(n) + ")"
	case wide:
		return "mgo_cnt64(" + wgslExpr(n) + ")"
	}
	return "u32(" + wgslExpr(n) + ")"
}

var wgslThread = map[string]string{
	"Global": "mgo_gid", "Local": "mgo_lid", "Group": "mgo_wid", "Grid": "mgo_nwg", "GroupSize": "mgo_wsize",
}

// wgslExpr is the WGSL of e. Every operation is in parentheses, as WGSL
// wants for mixed operators.
func wgslExpr(e kExpr) string {
	switch e := e.(type) {
	case kLit:
		return wgslLit(e)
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
		return "(" + wgslExpr(e.x) + ")"
	case kAtomic:
		args := []string{"&" + wgslExpr(e.x)}
		if e.op == "cas" {
			// atomicCompareExchangeWeak may fail spuriously: the helper
			// tries again while the old value is the one asked for.
			args = []string{wgslCheckedIndex(e.x)}
		}
		for _, a := range e.args {
			args = append(args, wgslExpr(a))
		}
		return wgslAtomic[e.op] + e.p.nameIf(e.op == "cas") + "(" + strings.Join(args, ", ") + ")"
	case kIndex:
		if e.konst != "" {
			return fmt.Sprintf("%s[%s]", wgslExpr(e.x), e.konst)
		}
		return fmt.Sprintf("%s[mgo_bc(%s, %s, %du)]", wgslExpr(e.x), wgslExpr(e.i), wgslExpr(e.n), e.check)
	case kU32Lit:
		return strconv.FormatUint(e.n, 10) + "u"
	case kBitcastU32, kBitsF32:
		var x kExpr
		if b, ok := e.(kBitcastU32); ok {
			x = b.x
		} else {
			x = e.(kBitsF32).x
		}
		return "bitcast<u32>(" + wgslExpr(x) + ")"
	case kFromBits:
		return "bitcast<f32>(" + wgslExpr(e.x) + ")"
	case kCall:
		args := make([]string, len(e.args))
		for i, a := range e.args {
			args[i] = wgslExpr(a)
		}
		return e.name + "(" + strings.Join(args, ", ") + ")"
	case kUnary:
		x := wgslExpr(e.x)
		switch e.op {
		case token.SUB:
			if e.t == kU64 {
				return "mgo_sub64(vec2<u32>(0u, 0u), " + x + ")"
			}
			if e.u32 {
				return "(0u - " + x + ")" // WGSL has no unary minus on u32
			}
			return "(-" + x + ")"
		case token.NOT:
			return "(!" + x + ")"
		}
		return "(~" + x + ")"
	case kBinary:
		x, y := wgslExpr(e.x), wgslExpr(e.y)
		if e.t == kU64 {
			switch e.op {
			case token.ADD, token.SUB, token.MUL:
				return wgslU64Ops[e.op] + "(" + x + ", " + y + ")"
			case token.EQL:
				return "all(" + x + " == " + y + ")"
			case token.NEQ:
				return "any(" + x + " != " + y + ")"
			case token.LSS:
				return "mgo_lt64(" + x + ", " + y + ")"
			case token.GTR:
				return "mgo_lt64(" + y + ", " + x + ")"
			case token.LEQ:
				return "(!mgo_lt64(" + y + ", " + x + "))"
			case token.GEQ:
				return "(!mgo_lt64(" + x + ", " + y + "))"
			case token.AND_NOT:
				return "(" + x + " & (~" + y + "))"
			}
			return "(" + x + " " + e.op.String() + " " + y + ")" // &, |, ^ work on each word
		}
		switch {
		case e.f32 && e.op == token.MUL:
			// A multiply by the uniform 1 rounds x * y: a fused
			// multiply-add of the product and 1 gives Go's result.
			return "(" + x + " * " + y + " * mgo_u.mgo_one)"
		case e.f32:
			return "mgo_fdiv(" + x + ", " + y + ")"
		case e.op == token.AND_NOT:
			return "(" + x + " & (~" + y + "))"
		case e.bare:
			return x + " " + e.op.String() + " " + y
		}
		return "(" + x + " " + e.op.String() + " " + y + ")"
	case kDiv:
		fn := "mgo_div_"
		if e.rem {
			fn = "mgo_rem_"
		}
		return fmt.Sprintf("%s%s(%s, %s, %du)", fn, e.t.wgsl(), wgslExpr(e.x), wgslExpr(e.y), e.check)
	case kShift:
		op := token.SHL
		if e.right {
			op = token.SHR
		}
		x := wgslExpr(e.x)
		if e.t == kU64 {
			fn := "mgo_shl64"
			if e.right {
				fn = "mgo_shr64"
			}
			if e.k >= 0 {
				return fmt.Sprintf("%s(%s, %du)", fn, x, e.k)
			}
			return fmt.Sprintf("%s(%s, %s)", fn, x, wgslCount(e.n, e.signed, e.wide))
		}
		if e.k >= 0 {
			return fmt.Sprintf("(%s %s %du)", x, op, e.k)
		}
		fn := "mgo_shl_"
		if e.right {
			fn = "mgo_shr_"
		}
		return fmt.Sprintf("%s%s(%s, %s)", fn, e.t.wgsl(), x, wgslCount(e.n, e.signed, e.wide))
	case kConvert:
		if l, ok := e.x.(kLit); ok && l.t == kNone && e.to.scalar == kU64 {
			x, _ := constant.Uint64Val(constant.ToInt(l.v))
			return wgslU64(x)
		}
		x := wgslExpr(e.x)
		switch {
		case e.to.scalar == kU64 && e.from == kI32:
			return "mgo_i64(" + x + ")"
		case e.to.scalar == kU64 && e.from == kU64:
			return x
		case e.to.scalar == kU64:
			return "vec2<u32>(" + x + ", 0u)"
		case e.from == kU64 && e.to.scalar == kU32:
			return "(" + x + ").x"
		case e.from == kU64 && e.to.scalar == kI32:
			return "bitcast<i32>((" + x + ").x)"
		}
		return fmt.Sprintf("%s(%s)", e.to.wgsl(), x)
	case kMinMax:
		name := "min"
		if e.max {
			name = "max"
		}
		r := wgslExpr(e.args[0])
		for _, a := range e.args[1:] {
			r = fmt.Sprintf("%s(%s, %s)", name, r, wgslExpr(a))
		}
		return r
	case kMath:
		args := make([]string, len(e.args))
		for i, a := range e.args {
			args[i] = wgslExpr(a)
		}
		name := e.name
		if name == "sqrt" {
			name = "mgo_fsqrt" // Go's rounding (wgslHelpers)
		}
		return name + "(" + strings.Join(args, ", ") + ")"
	}
	panic(fmt.Sprintf("wgsl: expression %T", e))
}

// wgslWriter prints the statements of a kernel body.
type wgslWriter struct {
	b     strings.Builder
	depth int
}

func (w *wgslWriter) line(format string, args ...any) {
	w.b.WriteString(strings.Repeat("\t", w.depth+1))
	fmt.Fprintf(&w.b, format, args...)
	w.b.WriteByte('\n')
}

func (w *wgslWriter) block(list []kStmt) {
	for _, s := range list {
		w.stmt(s)
	}
}

func (w *wgslWriter) stmt(s kStmt) {
	switch s := s.(type) {
	case kVarDecl:
		if s.init == nil {
			w.line("var %s: %s;", s.name, s.t.wgsl())
			return
		}
		w.line("var %s: %s = %s;", s.name, s.t.wgsl(), wgslExpr(s.init))
	case kDiscard:
		if _, ok := s.x.(kAtomic); ok {
			w.line("%s;", wgslExpr(s.x)) // atomicStore has no result for _ =
			break
		}
		w.line("_ = %s;", wgslExpr(s.x))
	case kAssign:
		w.line("%s = %s;", wgslExpr(s.l), wgslExpr(s.r))
	case kOpAssign:
		if fn, ok := wgslU64Ops[tokenOf(s.op)]; ok && s.t == kU64 {
			l := wgslExpr(s.l)
			w.line("%s = %s(%s, %s);", l, fn, l, wgslExpr(s.r))
			return
		}
		w.line("%s %s= %s;", wgslExpr(s.l), s.op, wgslExpr(s.r))
	case kLet:
		w.line("let %s = %s;", s.name, wgslExpr(s.x))
	case kBlock:
		w.line("{")
		w.depth++
		w.block(s.list)
		w.depth--
		w.line("}")
	case kIf:
		w.line("if (%s) {", wgslExpr(s.cond))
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
		w.line("loop {")
		w.depth++
		if s.cond != nil {
			w.line("if (!(%s)) { break; }", wgslExpr(s.cond))
		}
		w.block(s.body)
		if s.cont != nil {
			w.line("continuing {")
			w.depth++
			w.block(s.cont)
			w.depth--
			w.line("}")
		}
		w.depth--
		w.line("}")
	case kBreak:
		w.line("break;")
	case kContinue:
		w.line("continue;")
	case kReturn:
		if s.x != nil {
			w.line("return %s;", wgslExpr(s.x))
			return
		}
		w.line("return;")
	case kBarrier:
		w.line("workgroupBarrier();")
	default:
		panic(fmt.Sprintf("wgsl: statement %T", s))
	}
}

var wgslHelpers = map[string]string{
	"mgo_fail":    "fn mgo_fail(site: u32) {\n\tatomicMax(&mgo_err, site);\n}\n",
	"mgo_bc":      "fn mgo_bc(i: u32, n: u32, site: u32) -> u32 {\n\tif (i >= n) {\n\t\tmgo_fail(site);\n\t\treturn 0u;\n\t}\n\treturn i;\n}\n",
	"mgo_div_i32": "fn mgo_div_i32(a: i32, b: i32, site: u32) -> i32 {\n\tif (b == 0i) {\n\t\tmgo_fail(site);\n\t\treturn 0i;\n\t}\n\tif (b == -1i) {\n\t\treturn 0i - a;\n\t}\n\treturn a / b;\n}\n",
	"mgo_rem_i32": "fn mgo_rem_i32(a: i32, b: i32, site: u32) -> i32 {\n\tif (b == 0i) {\n\t\tmgo_fail(site);\n\t\treturn 0i;\n\t}\n\tif (b == -1i) {\n\t\treturn 0i;\n\t}\n\treturn a % b;\n}\n",
	"mgo_div_u32": "fn mgo_div_u32(a: u32, b: u32, site: u32) -> u32 {\n\tif (b == 0u) {\n\t\tmgo_fail(site);\n\t\treturn 0u;\n\t}\n\treturn a / b;\n}\n",
	"mgo_rem_u32": "fn mgo_rem_u32(a: u32, b: u32, site: u32) -> u32 {\n\tif (b == 0u) {\n\t\tmgo_fail(site);\n\t\treturn 0u;\n\t}\n\treturn a % b;\n}\n",
	"mgo_shl_i32": "fn mgo_shl_i32(a: i32, s: u32) -> i32 {\n\treturn select(a << min(s, 31u), 0i, s >= 32u);\n}\n",
	"mgo_shl_u32": "fn mgo_shl_u32(a: u32, s: u32) -> u32 {\n\treturn select(a << min(s, 31u), 0u, s >= 32u);\n}\n",
	"mgo_shr_i32": "fn mgo_shr_i32(a: i32, s: u32) -> i32 {\n\treturn a >> min(s, 31u);\n}\n",
	"mgo_shr_u32": "fn mgo_shr_u32(a: u32, s: u32) -> u32 {\n\treturn select(a >> min(s, 31u), 0u, s >= 32u);\n}\n",
	"mgo_fdiv":    mgoFdiv,
	"mgo_fsqrt":   mgoFsqrt,
	"mgo_u64":     mgoU64,
}

// The u64 helpers: a u64 is a vec2<u32> with its low word first. &, |, ^
// and ~ work on each word, the helpers do the rest with Go's results:
// +, - and * wrap, and a shift by 64 or more gives 0.
const mgoU64 = `fn mgo_add64(a: vec2<u32>, b: vec2<u32>) -> vec2<u32> {
	let lo = a.x + b.x;
	return vec2<u32>(lo, a.y + b.y + select(0u, 1u, lo < a.x));
}
fn mgo_sub64(a: vec2<u32>, b: vec2<u32>) -> vec2<u32> {
	return vec2<u32>(a.x - b.x, a.y - b.y - select(0u, 1u, a.x < b.x));
}
fn mgo_mul32(a: u32, b: u32) -> vec2<u32> {
	let a0 = a & 0xffffu;
	let a1 = a >> 16u;
	let b0 = b & 0xffffu;
	let b1 = b >> 16u;
	let w0 = a0 * b0;
	let t = a1 * b0 + (w0 >> 16u);
	let w1 = (t & 0xffffu) + a0 * b1;
	return vec2<u32>((w1 << 16u) | (w0 & 0xffffu), a1 * b1 + (t >> 16u) + (w1 >> 16u));
}
fn mgo_mul64(a: vec2<u32>, b: vec2<u32>) -> vec2<u32> {
	let p = mgo_mul32(a.x, b.x);
	return vec2<u32>(p.x, p.y + a.x * b.y + a.y * b.x);
}
fn mgo_shl64(a: vec2<u32>, s: u32) -> vec2<u32> {
	if (s >= 64u) {
		return vec2<u32>(0u, 0u);
	}
	if (s >= 32u) {
		return vec2<u32>(0u, a.x << (s - 32u));
	}
	if (s == 0u) {
		return a;
	}
	return vec2<u32>(a.x << s, (a.y << s) | (a.x >> (32u - s)));
}
fn mgo_shr64(a: vec2<u32>, s: u32) -> vec2<u32> {
	if (s >= 64u) {
		return vec2<u32>(0u, 0u);
	}
	if (s >= 32u) {
		return vec2<u32>(a.y >> (s - 32u), 0u);
	}
	if (s == 0u) {
		return a;
	}
	return vec2<u32>((a.x >> s) | (a.y << (32u - s)), a.y >> s);
}
fn mgo_lt64(a: vec2<u32>, b: vec2<u32>) -> bool {
	return a.y < b.y || (a.y == b.y && a.x < b.x);
}
fn mgo_cnt64(n: vec2<u32>) -> u32 {
	return select(n.x, 64u, n.y != 0u);
}
fn mgo_i64(x: i32) -> vec2<u32> {
	return vec2<u32>(bitcast<u32>(x), select(0u, 0xffffffffu, x < 0i));
}
`

// mgo_fsqrt is sqrt(x) rounded as Go rounds it: WGSL's sqrt may be off by
// a few ulps, and a GPU may flush a subnormal x to 0. With x = m * 2^e (m
// an integer, e even), q is the floor of the square root of n = m * 2^k
// (a 24-bit result). The remainder n - q*q is small, so u32 arithmetic,
// which wraps, gives it exactly. q rounds up when the remainder is more
// than q (a tie cannot occur). 0, -0, +Inf and NaN give x; x < 0 gives NaN.
const mgoFsqrt = `fn mgo_fsqrt(x: f32) -> f32 {
	let bx = bitcast<u32>(x);
	let ex = (bx >> 23u) & 255u;
	if ((bx & 0x7fffffffu) == 0u || bx == 0x7f800000u || (ex == 255u && (bx & 0x7fffffu) != 0u)) {
		return x;
	}
	if ((bx >> 31u) != 0u) {
		return bitcast<f32>((bx & 0x7fffffffu) | 0x7fc00000u); // NaN: WGSL has no NaN constant
	}
	var m = bx & 0x7fffffu;
	var e = i32(ex) - 150i;
	if (ex == 0u) {
		let s = countLeadingZeros(m) - 8u;
		m = m << s;
		e = -149i - i32(s);
	} else {
		m = m | 0x800000u;
	}
	if ((e & 1i) != 0i) {
		m = m << 1u;
		e -= 1i;
	}
	let k = select(24u, 22u, m >= 0x1000000u);
	var q = u32(ldexp(sqrt(f32(m)), i32(k / 2u)));
	let n = m << k;
	var r = bitcast<i32>(n - q * q);
	for (var i = 0u; i < 4u; i++) {
		if (r < 0i) {
			q -= 1u;
			r += i32(2u * q + 1u);
		} else if (r > i32(2u * q)) {
			r -= i32(2u * q + 1u);
			q += 1u;
		}
	}
	if (r > i32(q)) {
		q += 1u;
	}
	return ldexp(f32(q), (e - i32(k)) / 2i);
}
`

// mgo_fdiv is x / y rounded as Go rounds it: WGSL's x / y may be 2.5 ulps
// off, and its fma need not be fused, so the helper corrects the quotient
// with integers. q estimates the quotient of the significands of x and y
// (24-bit integers) scaled to 24 bits. r is the remainder of that division:
// u32 arithmetic wraps, but r is small, so it is exact. A few steps make
// q the floor, then q rounds to nearest, ties to even. An operand that is
// 0, subnormal, infinite or NaN, or a quotient outside the normal range,
// gives WGSL's x / y.
const mgoFdiv = `fn mgo_fdiv(x: f32, y: f32) -> f32 {
	let bx = bitcast<u32>(x);
	let by = bitcast<u32>(y);
	let ex = (bx >> 23u) & 255u;
	let ey = (by >> 23u) & 255u;
	let mx = (bx & 0x7fffffu) | 0x800000u;
	let my = (by & 0x7fffffu) | 0x800000u;
	let s = select(24u, 23u, mx >= my);
	var q = u32(round(ldexp(f32(mx) / f32(my), i32(s))));
	var r = bitcast<i32>((mx << s) - q * my);
	for (var k = 0u; k < 4u; k++) {
		if (r < 0i) {
			q -= 1u;
			r += i32(my);
		} else if (r >= i32(my)) {
			q += 1u;
			r -= i32(my);
		}
	}
	if (2i * r > i32(my) || (2i * r == i32(my) && (q & 1u) == 1u)) {
		q += 1u;
	}
	let e = i32(ex) - i32(ey) - i32(s);
	let v = bitcast<u32>(ldexp(f32(q), e)) | ((bx ^ by) & 0x80000000u);
	let ok = ex - 1u < 254u && ey - 1u < 254u && e >= -149i && e <= 104i;
	return select(x / y, bitcast<f32>(v), ok);
}
`

// module assembles the shader: bindings, helpers and the entry point.
func (g *kernelGen) wgslModule() *KernelResult {
	r := &KernelResult{Uniform: -1, Err: -1, One: -1, Shared: len(g.shared) > 0 || g.barrier}
	var b strings.Builder
	b.WriteString("// Kernel " + g.fn.Name.Name + ", written by marmot gen.\n")
	binding := 0
	var uniform []string
	slices := 0
	for _, p := range g.order {
		if p.slice && p.used {
			slices++
		}
	}
	if max := 7; slices > max {
		g.errorf(g.fn, "a kernel takes at most %d slices: WebGPU binds at most 8 storage buffers, and the kernel uses one for its errors", max)
		return &KernelResult{Errors: g.errs}
	}
	for _, p := range g.order {
		kp := KernelParam{Binding: -1, Offset: -1, Len: -1}
		switch {
		case p.slice && p.used:
			access := "read"
			if p.written {
				access = "read_write"
			}
			t := p.t.wgsl()
			if p.atomic {
				t = "atomic<" + t + ">"
			}
			fmt.Fprintf(&b, "@group(0) @binding(%d) var<storage, %s> %s: array<%s>;\n", binding, access, p.name, t)
			kp.Binding, kp.Written = binding, p.written
			binding++
			if p.lenUsed {
				kp.Len = 4 * len(uniform)
				uniform = append(uniform, fmt.Sprintf("\t%s_len: u32,\n", p.name))
			}
		case !p.slice && p.used:
			kp.Offset = 4 * len(uniform)
			t := p.t.wgsl()
			if p.t == kBool {
				t = "u32"
			}
			uniform = append(uniform, fmt.Sprintf("\t%s: %s,\n", p.name, t))
		}
		r.Params = append(r.Params, kp)
	}
	if g.help["mgo_one"] {
		r.One = 4 * len(uniform)
		uniform = append(uniform, "\tmgo_one: f32,\n")
	}
	if len(uniform) > 0 {
		b.WriteString("struct MgoParams {\n" + strings.Join(uniform, "") + "}\n")
		fmt.Fprintf(&b, "@group(0) @binding(%d) var<uniform> mgo_u: MgoParams;\n", binding)
		r.Uniform, r.UniformSize = binding, (4*len(uniform)+15)&^15
		binding++
	}
	if g.help["mgo_fail"] {
		fmt.Fprintf(&b, "@group(0) @binding(%d) var<storage, read_write> mgo_err: atomic<u32>;\n", binding)
		r.Err = binding
		r.Pos = g.pos
	}
	b.WriteString("const mgo_wsize = vec3<u32>(MGO_WX, MGO_WY, MGO_WZ);\n")
	for _, s := range g.shared {
		fmt.Fprintf(&b, "var<workgroup> %s: %s;\n", s.name, s.t.wgsl())
	}
	for _, name := range []string{"mgo_fail", "mgo_bc", "mgo_div_i32", "mgo_rem_i32", "mgo_div_u32", "mgo_rem_u32", "mgo_shl_i32", "mgo_shl_u32", "mgo_shr_i32", "mgo_shr_u32", "mgo_fdiv", "mgo_fsqrt", "mgo_u64"} {
		if g.help[name] {
			b.WriteString(wgslHelpers[name])
		}
	}
	for _, l := range g.libs {
		var ps []string
		for _, p := range l.params {
			ps = append(ps, p.name+": "+p.t.wgsl())
		}
		fmt.Fprintf(&b, "fn %s(%s) -> %s {\n", l.name, strings.Join(ps, ", "), l.ret.wgsl())
		w := &wgslWriter{}
		w.block(l.body)
		b.WriteString(w.b.String())
		b.WriteString("}\n")
	}
	for _, p := range g.order {
		if p.cas {
			b.WriteString(wgslCas(p))
		}
	}
	b.WriteString("@compute @workgroup_size(MGO_WX, MGO_WY, MGO_WZ)\n")
	b.WriteString("fn main(@builtin(global_invocation_id) mgo_gid: vec3<u32>, @builtin(local_invocation_id) mgo_lid: vec3<u32>, @builtin(workgroup_id) mgo_wid: vec3<u32>, @builtin(num_workgroups) mgo_nwg: vec3<u32>) {\n")
	w := &wgslWriter{}
	w.block(g.body)
	b.WriteString(w.b.String())
	b.WriteString("}\n")
	r.WGSL = b.String()
	return r
}

// wgslAtomic is the WGSL function of each kAtomic op. The helper of cas
// takes the name of its slice after it.
var wgslAtomic = map[string]string{
	"load": "atomicLoad", "store": "atomicStore", "add": "atomicAdd", "swap": "atomicExchange", "and": "atomicAnd",
	"or": "atomicOr", "xor": "atomicXor", "min": "atomicMin", "max": "atomicMax", "cas": "mgo_cas_",
}

// nameIf is the name of p when ok, else "".
func (p *kparam) nameIf(ok bool) string {
	if ok {
		return p.name
	}
	return ""
}

// wgslCheckedIndex is the checked index of x, an element of a slice.
func wgslCheckedIndex(x kIndex) string {
	return fmt.Sprintf("mgo_bc(%s, %s, %du)", wgslExpr(x.i), wgslExpr(x.n), x.check)
}

// wgslCas is the compare and swap helper of slice p: Go's
// CompareAndSwap does not fail spuriously.
func wgslCas(p *kparam) string {
	t := p.t.wgsl()
	return "fn mgo_cas_" + p.name + "(i: u32, o: " + t + ", n: " + t + `) -> bool {
	loop {
		let r = atomicCompareExchangeWeak(&` + p.name + `[i], o, n);
		if (r.exchanged) {
			return true;
		}
		if (r.old_value != o) {
			return false;
		}
	}
}
`
}
