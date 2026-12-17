// math.FMA on edge values, on random values (subnormals, cancellation,
// overflow) and in a loop. gc emits VFMADD behind a CPU check on
// GOAMD64=v1 and calls its software FMA otherwise. marmot gives such
// functions an x86-64 v3 copy, and code without FMA calls the runtime's
// rt_fma. The program runs itself again with MARMOT_X86_LEVEL=1 and 2
// (code without FMA) and checks that the output is the same.
//
// A NaN that an invalid operation makes (0*Inf, Inf-Inf) with no NaN
// operand has bits that the hardware picks: x86-64 makes 0xFFF8000000000000
// and arm64 makes 0x7FF8000000000000. For 0*Inf plus a NaN z, x86-64
// returns z and arm64 returns its default NaN. Go does not specify NaN
// bits, so the test prints these NaNs as one value. In all other cases a
// NaN operand keeps its bits.
package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strings"
)

var edges = []float64{
	0, math.Copysign(0, -1), 1, -1, 0.5, 3, -7.25, 1e308, -1e308, 5e-324, -5e-324,
	2.2250738585072014e-308, math.MaxFloat64, math.SmallestNonzeroFloat64, 1 + 0x1p-52, 1 - 0x1p-53,
	math.Inf(1), math.Inf(-1), math.NaN(), 0x1p-1074 * 3, 1e-310, 0x1p1023,
}

//go:noinline
func one(x, y, z float64) float64 { return math.FMA(x, y, z) }

//go:noinline
func withFloor(x, y, z float64) float64 { return math.FMA(math.Floor(x), y, z) }

//go:noinline
func dot(a, b []float64) float64 {
	s := 0.0
	for i := range a {
		s = math.FMA(a[i], b[i], s)
	}
	return s
}

//go:noinline
func axpy(y, x []float64, a float64) {
	for i := range y {
		y[i] = math.FMA(a, x[i], y[i])
	}
}

var seed uint64 = 88172645463325252

func next() uint64 {
	seed ^= seed << 13
	seed ^= seed >> 7
	seed ^= seed << 17
	return seed
}

// bits gives the bits of r = FMA(x, y, z). A NaN made from operands that
// are not NaN, or from 0*Inf plus a NaN, is one value.
func bits(r, x, y, z float64) uint64 {
	if r != r && x == x && y == y && (z == z || x*y != x*y) {
		return 0x7FF8000000000000
	}
	return math.Float64bits(r)
}

func pick() float64 {
	r := next()
	switch r % 6 {
	case 0:
		return math.Float64frombits(next())
	case 1:
		return math.Float64frombits(next() & 0x800FFFFFFFFFFFFF) // subnormal
	case 2:
		return float64(int64(next()%2001)-1000) * 0.125
	case 3:
		return math.Float64frombits(next()&0x800FFFFFFFFFFFFF | uint64(1023+int(next()%120)-60)<<52)
	default:
		return math.Float64frombits(next()&0x800FFFFFFFFFFFFF | (1+next()%2046)<<52)
	}
}

func report() string {
	var b strings.Builder
	for _, x := range edges {
		for _, y := range edges {
			h := uint64(0)
			for _, z := range edges {
				h = h*31 + bits(one(x, y, z), x, y, z)
			}
			fmt.Fprintf(&b, "%x ", h)
		}
		b.WriteByte('\n')
	}
	h, nan := uint64(0), 0
	for i := 0; i < 200000; i++ {
		x, y, z := pick(), pick(), pick()
		if i%3 == 0 {
			z = -x * y // cancellation
		}
		r := one(x, y, z)
		if r != r {
			nan++
			continue
		}
		h = h*1000003 ^ math.Float64bits(r)
	}
	fmt.Fprintf(&b, "random %x nan %d\n", h, nan)
	// One NaN operand (payload, sign, signaling) with other values: the
	// result is that NaN, made quiet. With two NaN operands the
	// result depends on the operand order the compiler picks for VFMADD, as
	// for an add or a multiply, so the test does not use two.
	nans := []float64{math.Float64frombits(0x7FF8000000000002), math.Float64frombits(0xFFF8000000000003),
		math.Float64frombits(0x7FF0000000000004)}
	others := []float64{1, 0, math.Inf(1), math.Inf(-1), -2.5}
	h = 0
	for _, n := range nans {
		for _, u := range others {
			for _, v := range others {
				h = h*31 + bits(one(n, u, v), n, u, v)
				h = h*31 + bits(one(u, n, v), u, n, v)
				h = h*31 + bits(one(u, v, n), u, v, n)
			}
		}
	}
	fmt.Fprintf(&b, "nans %x\n", h)
	fmt.Fprintf(&b, "floor %v %v\n", withFloor(2.75, 3, 0.1), withFloor(-2.25, 0x1p-30, 1))
	a, c := make([]float64, 1003), make([]float64, 1003)
	for i := range a {
		a[i] = 1 + float64(i)*0x1p-40
		c[i] = 1 - float64(i)*0x1p-40
	}
	fmt.Fprintf(&b, "dot %x\n", math.Float64bits(dot(a, c)))
	axpy(c, a, 0.1)
	h = 0
	for _, v := range c {
		h = h*31 + math.Float64bits(v)
	}
	fmt.Fprintf(&b, "axpy %x\n", h)
	return b.String()
}

func main() {
	out := report()
	fmt.Print(out)
	if os.Getenv("MARMOT_X86_LEVEL") != "" {
		return
	}
	for _, level := range []string{"1", "2"} {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "MARMOT_X86_LEVEL="+level)
		got, err := cmd.Output()
		if err != nil {
			fmt.Println("level", level, "run:", err)
			continue
		}
		fmt.Println("level", level, "same:", bytes.Equal(got, []byte(out)))
	}
}
