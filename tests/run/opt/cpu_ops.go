// math.Floor, Ceil, Trunc, RoundToEven and bits.OnesCount on edge values,
// one at a time and in loops. gc emits ROUNDSD and POPCNT behind a CPU
// check on GOAMD64=v1; marmot gives such functions an x86-64 v2 copy and
// expands the rounding exactly in the baseline copy. The program runs
// itself again with MARMOT_X86_LEVEL=1 (the baseline copies) and checks
// that the output is the same.
package main

import (
	"bytes"
	"fmt"
	"math"
	"math/bits"
	"os"
	"os/exec"
	"strings"
)

var floats = []float64{
	0, math.Copysign(0, -1), 0.5, -0.5, 1.5, -1.5, 2.5, -2.5, 0.49999999999999994, -0.49999999999999994,
	1, -1, 3.7, -3.7, 1e15 + 0.5, -1e15 - 0.5, 4503599627370495.5, -4503599627370495.5,
	4503599627370496, 9007199254740993, -9007199254740993, 1e300, -1e300, 5e-324, -5e-324,
	math.Inf(1), math.Inf(-1), math.NaN(), math.MaxFloat64, 2147483648.5, -9.223372036854776e18,
}

var ints = []uint64{0, 1, 0xff, 0x100, 0xffff, 0x10000, 0xffffffff, 1 << 32, 1<<63 | 1, ^uint64(0), 0x5555555555555555, 0x123456789abcdef0}

//go:noinline
func one(x float64) [4]float64 {
	return [4]float64{math.Floor(x), math.Ceil(x), math.Trunc(x), math.RoundToEven(x)}
}

//go:noinline
func sums(xs []float64) (f, c, t, r float64) {
	for _, x := range xs {
		if x != x || math.IsInf(x, 0) || math.Abs(x) > 1e17 {
			continue
		}
		f += math.Floor(x)
		c += math.Ceil(x)
		t += math.Trunc(x)
		r += math.RoundToEven(x)
	}
	return
}

//go:noinline
func pops(xs []uint64) (a, b, c, d int) {
	for _, x := range xs {
		a += bits.OnesCount64(x)
		b += bits.OnesCount32(uint32(x))
		c += bits.OnesCount16(uint16(x))
		d += bits.OnesCount8(uint8(x))
	}
	return
}

func report() string {
	var b strings.Builder
	for _, x := range floats {
		r := one(x)
		fmt.Fprintf(&b, "%v:", x)
		for _, v := range r {
			fmt.Fprintf(&b, " %v/%x", v, math.Float64bits(v))
		}
		b.WriteByte('\n')
	}
	f, c, t, r := sums(floats)
	fmt.Fprintf(&b, "sums %v %v %v %v\n", f, c, t, r)
	big := make([]float64, 1000)
	for i := range big {
		big[i] = float64(i-500) * 0.25
	}
	f, c, t, r = sums(big)
	fmt.Fprintf(&b, "loop %v %v %v %v\n", f, c, t, r)
	for _, x := range ints {
		fmt.Fprintf(&b, "%#x: %d %d %d %d\n", x, bits.OnesCount64(x), bits.OnesCount32(uint32(x)), bits.OnesCount16(uint16(x)), bits.OnesCount8(uint8(x)))
	}
	p1, p2, p3, p4 := pops(ints)
	fmt.Fprintf(&b, "pops %d %d %d %d\n", p1, p2, p3, p4)
	return b.String()
}

func main() {
	out := report()
	if os.Getenv("MARMOT_X86_LEVEL") != "" {
		fmt.Print(out)
		return
	}
	fmt.Print(out)
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "MARMOT_X86_LEVEL=1")
	base, err := cmd.Output()
	if err != nil {
		fmt.Println("baseline run:", err)
		return
	}
	fmt.Println("baseline same:", bytes.Equal(base, []byte(out)))
}
