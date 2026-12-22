package gpu

import (
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"testing"
)

// mathInputs are float32 values across the range: small, near multiples of
// pi/4, past the trig reduction threshold (2**29), huge, and the specials.
func mathInputs() []float32 {
	xs := []float32{0, float32(math.Copysign(0, -1)), 1, -1, 0.5, 0.625, 2, 10, 44, 88, 89, 710,
		float32(math.Pi / 4), float32(math.Pi / 2), float32(math.Pi), 1 << 29, 1<<29 + 64, 1e10, 1e20, 3e38,
		math.MaxFloat32, math.SmallestNonzeroFloat32, float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.NaN())}
	for i := 0; i < 20000; i++ {
		// A spread of magnitudes: i/97 * 10**(i%9 - 4), both signs.
		x := float32(float64(i)/97*math.Pow(10, float64(i%9-4))) * float32(1-2*(i%2))
		xs = append(xs, x)
	}
	return xs
}

func same32(a, b float32) bool {
	return math.Float32bits(a) == math.Float32bits(b) || a != a && b != b
}

// ulps is the distance of a and b in units of the last place of float64.
func ulps(a, b float64) uint64 {
	if a == b || a != a && b != b {
		return 0
	}
	ia, ib := int64(math.Float64bits(a)), int64(math.Float64bits(b))
	if ia < 0 {
		ia = math.MinInt64 - ia
	}
	if ib < 0 {
		ib = math.MinInt64 - ib
	}
	if ia > ib {
		return uint64(ia - ib)
	}
	return uint64(ib - ia)
}

// TestMathSinCos: Sin and Cos are math.Sin and math.Cos (portable code on
// every platform but s390x) rounded to float32, bit for bit.
func TestMathSinCos(t *testing.T) {
	for _, x := range mathInputs() {
		if g, w := Sin(x), float32(math.Sin(float64(x))); !same32(g, w) {
			t.Errorf("Sin(%g) = %g, want %g", x, g, w)
		}
		if g, w := Cos(x), float32(math.Cos(float64(x))); !same32(g, w) {
			t.Errorf("Cos(%g) = %g, want %g", x, g, w)
		}
	}
}

// TestMathExact: the helpers that replace math's give its bits.
func TestMathExact(t *testing.T) {
	for _, x32 := range mathInputs() {
		x := float64(x32)
		if g, w := Floor(x32), float32(math.Floor(x)); !same32(g, w) {
			t.Errorf("Floor(%g) = %g, want %g", x32, g, w)
		}
		if g, w := Ceil(x32), float32(math.Ceil(x)); !same32(g, w) {
			t.Errorf("Ceil(%g) = %g, want %g", x32, g, w)
		}
		gi, gf := modf(x)
		wi, wf := math.Modf(x)
		if ulps(gi, wi) != 0 || ulps(gf, wf) != 0 {
			t.Errorf("modf(%g) = %g, %g, want %g, %g", x, gi, gf, wi, wf)
		}
		fr, e := frexp(x)
		wfr, we := math.Frexp(x)
		if ulps(fr, wfr) != 0 || e != we {
			t.Errorf("frexp(%g) = %g, %d, want %g, %d", x, fr, e, wfr, we)
		}
		for _, k := range []int{-1100, -1074, -60, -1, 0, 1, 60, 1000, 1100} {
			if g, w := ldexp(x, k), math.Ldexp(x, k); ulps(g, w) != 0 {
				t.Errorf("ldexp(%g, %d) = %g, want %g", x, k, g, w)
			}
		}
		if isNaN(x) != math.IsNaN(x) || isInf(x, 0) != math.IsInf(x, 0) || isInf(x, 1) != math.IsInf(x, 1) ||
			isInf(x, -1) != math.IsInf(x, -1) || signbit(x) != math.Signbit(x) {
			t.Errorf("isNaN, isInf or signbit of %g differs from math", x)
		}
	}
}

// TestMathDeviceCalls: math.go calls only the functions of math and
// math/bits that codegen turns into one instruction (internal/codegen
// intrinsics.go: mathIntrinsics, mathBitCasts, bitsIntrinsic). The device
// version of a kernel takes no function of another package along, so any
// other call would keep a kernel that uses it on the CPU.
func TestMathDeviceCalls(t *testing.T) {
	ok := map[string]bool{
		"math.Sqrt": true, "math.Abs": true, "math.Copysign": true,
		"math.Float64bits": true, "math.Float64frombits": true,
		"math.Float32bits": true, "math.Float32frombits": true,
		"bits.Mul64": true, "bits.Add64": true, "bits.LeadingZeros64": true,
	}
	f, err := parser.ParseFile(token.NewFileSet(), "math.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		c, isCall := n.(*ast.CallExpr)
		if !isCall {
			return true
		}
		if sel, isSel := c.Fun.(*ast.SelectorExpr); isSel {
			if x, isID := sel.X.(*ast.Ident); isID && (x.Name == "math" || x.Name == "bits") && !ok[x.Name+"."+sel.Sel.Name] {
				t.Errorf("math.go calls %s.%s, which has no body on the device", x.Name, sel.Sel.Name)
			}
		}
		return true
	})
}

// TestMathPortable: exp, log and tanh are within 2 float64 ulps of package
// math, which uses assembly ports for some of them (amd64 Exp uses FMA).
// pow composes exp and log, so it may be 4 ulps away.
func TestMathPortable(t *testing.T) {
	xs := mathInputs()
	for _, x32 := range xs {
		x := float64(x32)
		for _, c := range []struct {
			name      string
			got, want float64
			max       uint64
		}{
			{"exp", exp(x), math.Exp(x), 2},
			{"log", log(x), math.Log(x), 2},
			{"tanh", tanh(x), math.Tanh(x), 2},
			{"pow(x, 2.5)", pow(x, 2.5), math.Pow(x, 2.5), 4},
			{"pow(1.5, x)", pow(1.5, x), math.Pow(1.5, x), 4},
			{"pow(x, -3)", pow(x, -3), math.Pow(x, -3), 4},
		} {
			if d := ulps(c.got, c.want); d > c.max {
				t.Errorf("%s at %g = %g, want %g (%d ulps)", c.name, x, c.got, c.want, d)
			}
		}
	}
}
