package kmath

import (
	"math"
	"math/bits"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/marmot/gpu"
)

// TestConstants checks the bits of each constant against the float64
// constant of package gpu's code.
func TestConstants(t *testing.T) {
	for _, c := range []struct {
		name string
		bits uint64
		want float64
	}{
		{"sin0", sin0, 1.58962301576546568060e-10},
		{"sin1", sin1, -2.50507477628578072866e-8},
		{"sin2", sin2, 2.75573136213857245213e-6},
		{"sin3", sin3, -1.98412698295895385996e-4},
		{"sin4", sin4, 8.33333333332211858878e-3},
		{"sin5", sin5, -1.66666666666666307295e-1},
		{"cos0", cos0, -1.13585365213876817300e-11},
		{"cos1", cos1, 2.08757008419747316778e-9},
		{"cos2", cos2, -2.75573141792967388112e-7},
		{"cos3", cos3, 2.48015872888517045348e-5},
		{"cos4", cos4, -1.38888888888730564116e-3},
		{"cos5", cos5, 4.16666666666665929218e-2},
		{"pi4a", pi4a, 7.85398125648498535156e-1},
		{"pi4b", pi4b, 3.77489470793079817668e-8},
		{"pi4c", pi4c, 2.69515142907905952645e-15},
		{"pi4", pi4, math.Pi / 4},
		{"fourByPi", fourByPi, 4 / math.Pi},
		{"one", one, 1},
		{"half", half, 0.5},
		{"threshold", threshold, 1 << 29},
		{"ln2Hi", ln2Hi, 6.93147180369123816490e-01},
		{"ln2Lo", ln2Lo, 1.90821492927058770002e-10},
		{"log2e", log2e, 1.44269504088896338700e+00},
		{"expOver", expOver, 7.09782712893383973096e+02},
		{"expUnder", expUnder, 7.45133219101941108420e+02},
		{"nearZero", nearZero, 1.0 / (1 << 28)},
		{"expP1", expP1, 1.66666666666666657415e-01},
		{"expP2", expP2, -2.77777777770155933842e-03},
		{"expP3", expP3, 6.61375632143793436117e-05},
		{"expP4", expP4, -1.65339022054652515390e-06},
		{"expP5", expP5, 4.13813679705723846039e-08},
		{"logL1", logL1, 6.666666666666735130e-01},
		{"logL2", logL2, 3.999999999940941908e-01},
		{"logL3", logL3, 2.857142874366239149e-01},
		{"logL4", logL4, 2.222219843214978396e-01},
		{"logL5", logL5, 1.818357216161805012e-01},
		{"logL6", logL6, 1.531383769920937332e-01},
		{"logL7", logL7, 1.479819860511658591e-01},
		{"sqrt2h", sqrt2h, math.Sqrt2 / 2},
		{"tanhMax", tanhMax, 0.5 * 8.8029691931113054295988e+01},
		{"tanhSmall", tanhSmall, 0.625},
		{"tanhP0", tanhP0, -9.64399179425052238628e-1},
		{"tanhP1", tanhP1, -9.92877231001918586564e1},
		{"tanhP2", tanhP2, -1.61468768441708447952e3},
		{"tanhQ0", tanhQ0, 1.12811678491632931402e2},
		{"tanhQ1", tanhQ1, 2.23548839060100448583e3},
		{"tanhQ2", tanhQ2, 4.84406305325125486048e3},
		{"powBig", powBig, 1 << 63},
		{"two", two, 2},
	} {
		if got := math.Float64bits(c.want); got != c.bits {
			t.Errorf("%s = %#x, want %#x", c.name, c.bits, got)
		}
	}
}

// randNormal is a random float64 with an exponent in [-400, 400].
func randNormal(r *rand.Rand) float64 {
	e := uint64(1023 - 400 + r.IntN(801))
	return math.Float64frombits(r.Uint64()&(1<<63|fracMask) | e<<52)
}

// TestSoftOps checks add, mul and the conversions against the hardware.
func TestSoftOps(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	n := 2_000_000
	if testing.Short() {
		n = 100_000
	}
	for i := 0; i < n; i++ {
		a, b := randNormal(r), randNormal(r)
		if i%7 == 0 { // close values: cancellation
			b = -math.Float64frombits(math.Float64bits(a) + uint64(r.IntN(5)) - 2)
		}
		if i%11 == 0 {
			b = 0
		}
		ab, bb := math.Float64bits(a), math.Float64bits(b)
		if got, want := add(ab, bb), math.Float64bits(a+b); got != want {
			t.Fatalf("add(%v, %v) = %#x, want %#x", a, b, got, want)
		}
		if got, want := mul(ab, bb), math.Float64bits(a*b); got != want {
			t.Fatalf("mul(%v, %v) = %#x, want %#x", a, b, got, want)
		}
		if b != 0 {
			if got, want := div(ab, bb), math.Float64bits(a/b); got != want {
				t.Fatalf("div(%v, %v) = %#x, want %#x", a, b, got, want)
			}
		}
		hi, _ := bits.Mul64(ab, bb)
		if got := mulHi(ab, bb); got != hi {
			t.Fatalf("mulHi(%#x, %#x) = %#x, want %#x", ab, bb, got, hi)
		}
		j := r.Uint64() >> (11 + r.IntN(53))
		if got, want := fromU64(j), math.Float64bits(float64(j)); got != want {
			t.Fatalf("fromU64(%d) = %#x, want %#x", j, got, want)
		}
		f := math.Abs(a)
		if f < 1<<53 {
			if got, want := toU64(math.Float64bits(f)), uint64(f); got != want {
				t.Fatalf("toU64(%v) = %d, want %d", f, got, want)
			}
		}
		if math.Abs(a) < 0x1p127 {
			if got, want := to32(ab), math.Float32bits(float32(a)); got != want {
				t.Fatalf("to32(%v) = %#x, want %#x", a, got, want)
			}
		}
		x := r.Uint32()
		if p := x & 0x7fffffff; p != 0 && p < 0x7f800000 {
			want := math.Float64bits(math.Sqrt(float64(math.Float32frombits(p))))
			if got := sqrt64(from32(p)); got != want {
				t.Fatalf("sqrt64(%#x) = %#x, want %#x", p, got, want)
			}
		}
		if x&0x7f800000 != 0x7f800000 {
			if got, want := from32(x), math.Float64bits(float64(math.Float32frombits(x))); got != want {
				t.Fatalf("from32(%#x) = %#x, want %#x", x, got, want)
			}
		}
	}
	for s := uint64(0); s < 64; s++ {
		x := uint64(1) << s
		if lz64(x) != 63-s || lz64(x|x>>1) != 63-s {
			t.Fatalf("lz64(1<<%d) = %d", s, lz64(x))
		}
	}
	if lz64(0) != 64 {
		t.Fatal("lz64(0) != 64")
	}
}

// edges are inputs at the ends of the paths of the functions.
var edges = []uint32{
	0, 0x80000000, 1, 0x80000001, 0x007fffff, 0x00800000, 0x7f7fffff, 0xff7fffff,
	0x7f800000, 0xff800000, 0x7fc00000, 0xffc00000, 0x7f800001, 0xff800001, 0x7fbfffff,
	math.Float32bits(1 << 29), math.Float32bits(1<<29) - 1, math.Float32bits(math.Pi / 4),
	math.Float32bits(math.Pi), math.Float32bits(math.Pi / 2), math.Float32bits(1e10), math.Float32bits(-1e30),
	0x3f800000, 0xbf800000, 0x3f000000, 0xbf000000, 0x40000000, 0xc0000000, 0x40400000, 0xc0400000,
	0x3f200000, 0xbf200000, 0x3f1fffff, 0x3e800000, 0x42b17218, 0x42b17217, 0xc2cff1b5, 0xc2ce8ed0,
	math.Float32bits(44.01), math.Float32bits(-44.02), math.Float32bits(709.8), math.Float32bits(-745.2),
	math.Float32bits(1 << 24), math.Float32bits(1<<24 + 2), math.Float32bits(0x1p63), math.Float32bits(-0x1p64),
	math.Float32bits(0x1p-28), math.Float32bits(-0x1p-29), math.Float32bits(math.Sqrt2 / 2), 0x3f3504f4,
}

// powY is the exponent the checks pair with the base x: its bits mix
// x into random bits, small and large integers, fractions near 1 and
// the edges.
func powY(x uint32) uint32 {
	h := x * 0x9e3779b1
	h ^= h >> 15
	h *= 0x85ebca6b
	h ^= h >> 13
	switch h >> 29 {
	case 2:
		return math.Float32bits(float32(int32(h&0xff) - 128))
	case 3:
		return math.Float32bits(float32(int32(h&0xffff)-32768) / 4096)
	case 4:
		return h&0x807fffff | (124+h>>8%7)<<23
	case 5:
		return edges[h%uint32(len(edges))]
	case 6:
		return math.Float32bits(float32(int32(h>>8&0xfffff) - 0x80000))
	}
	return h
}

func pow1(x uint32) uint32 { return Pow(x, powY(x)) }

func gpuPow1(f float32) float32 {
	return gpu.Pow(f, math.Float32frombits(powY(math.Float32bits(f))))
}

// funcs are the functions and their references. Pow takes the exponent
// powY of its base.
var funcs = []struct {
	name string
	soft func(uint32) uint32
	ref  func(float32) float32
}{
	{"Sin", Sin, gpu.Sin}, {"Cos", Cos, gpu.Cos}, {"Exp", Exp, gpu.Exp}, {"Log", Log, gpu.Log},
	{"Tanh", Tanh, gpu.Tanh}, {"Pow", pow1, gpuPow1},
}

func check(t *testing.T, x uint32) bool {
	f := math.Float32frombits(x)
	ok := true
	for _, fn := range funcs {
		if got, want := fn.soft(x), math.Float32bits(fn.ref(f)); got != want {
			t.Errorf("%s(%#x %g) = %#x, want %#x", fn.name, x, f, got, want)
			ok = false
		}
	}
	return ok
}

// TestFuncs checks the edges, the pairs of edges for Pow and a spread of
// inputs over all exponents.
func TestFuncs(t *testing.T) {
	for _, x := range edges {
		check(t, x)
		for _, y := range edges {
			fx, fy := math.Float32frombits(x), math.Float32frombits(y)
			if got, want := Pow(x, y), math.Float32bits(gpu.Pow(fx, fy)); got != want {
				t.Errorf("Pow(%#x %g, %#x %g) = %#x, want %#x", x, fx, y, fy, got, want)
			}
		}
	}
	step := uint32(4099)
	if testing.Short() {
		step = 65521
	}
	bad := 0
	for x := uint64(0); x < 1<<32; x += uint64(step) {
		if !check(t, uint32(x)) {
			if bad++; bad > 20 {
				t.Fatal("too many differences")
			}
		}
	}
}

// TestAll checks every float32 input, for Pow with the exponent powY. It
// runs with MARMOT_KMATH_ALL=1 only: it takes many minutes. Set
// MARMOT_KMATH_FUNCS to a list such as Exp,Pow to check those only.
func TestAll(t *testing.T) {
	if os.Getenv("MARMOT_KMATH_ALL") != "1" {
		t.Skip("set MARMOT_KMATH_ALL=1 to check every float32 input")
	}
	only := os.Getenv("MARMOT_KMATH_FUNCS")
	for _, fn := range funcs {
		if only != "" && !slices.Contains(strings.Split(only, ","), fn.name) {
			continue
		}
		start := time.Now()
		var bad, next atomic.Uint64
		var mu sync.Mutex
		var first []uint32
		var wg sync.WaitGroup
		for range runtime.GOMAXPROCS(0) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					c := next.Add(1) - 1
					if c >= 1<<16 {
						return
					}
					for x := c << 16; x < (c+1)<<16; x++ {
						if fn.soft(uint32(x)) != math.Float32bits(fn.ref(math.Float32frombits(uint32(x)))) {
							if bad.Add(1) <= 10 {
								mu.Lock()
								first = append(first, uint32(x))
								mu.Unlock()
							}
						}
					}
				}
			}()
		}
		wg.Wait()
		t.Logf("%s: %d of 4294967296 inputs differ, %v, %d threads", fn.name, bad.Load(), time.Since(start).Round(time.Second), runtime.GOMAXPROCS(0))
		for _, x := range first {
			t.Errorf("%s(%#x): got %#x, want %#x", fn.name, x, fn.soft(x), math.Float32bits(fn.ref(math.Float32frombits(x))))
		}
	}
}
