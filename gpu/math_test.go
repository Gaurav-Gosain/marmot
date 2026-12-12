package gpu

import (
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

// TestMathPortable: exp, log and tanh are within one float64 ulp of package
// math, which uses assembly ports for some of them. pow composes exp and log,
// so it may be 4 ulps away where math.Exp and math.Log are assembly.
func TestMathPortable(t *testing.T) {
	xs := mathInputs()
	for _, x32 := range xs {
		x := float64(x32)
		for _, c := range []struct {
			name      string
			got, want float64
			max       uint64
		}{
			{"exp", exp(x), math.Exp(x), 1},
			{"log", log(x), math.Log(x), 1},
			{"tanh", tanh(x), math.Tanh(x), 1},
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
