// Float rounding in functions that get an x86-64 baseline copy (no
// SSE4.1) must not call the C library: builds do not link libm. LLVM
// narrows float32(math.Floor(float64(x))) to a floor of f32 and vectorizes
// the loops, and without SSE4.1 it lowers each form to a call of floorf,
// ceilf, truncf or roundevenf (or their vector forms) that no library
// defines, so the link failed at -O 2 and -release. The program checks each
// result against a table, the sign of each zero included.
package main

import (
	"fmt"
	"math"
)

//go:noinline
func floor32(x float32) float32 { return float32(math.Floor(float64(x))) }

//go:noinline
func ceil32(x float32) float32 { return float32(math.Ceil(float64(x))) }

//go:noinline
func trunc32(x float32) float32 { return float32(math.Trunc(float64(x))) }

//go:noinline
func even32(x float32) float32 { return float32(math.RoundToEven(float64(x))) }

//go:noinline
func floor64(x float64) float64 { return math.Floor(x) }

//go:noinline
func floorAll32(dst, src []float32) {
	for i := range src {
		dst[i] = float32(math.Floor(float64(src[i])))
	}
}

//go:noinline
func ceilAll32(dst, src []float32) {
	for i := range src {
		dst[i] = float32(math.Ceil(float64(src[i])))
	}
}

//go:noinline
func truncAll64(dst, src []float64) {
	for i := range src {
		dst[i] = math.Trunc(src[i])
	}
}

//go:noinline
func evenAll64(dst, src []float64) {
	for i := range src {
		dst[i] = math.RoundToEven(src[i])
	}
}

type row struct{ x, floor, ceil, trunc, even float32 }

var negZero = float32(math.Copysign(0, -1))

var rows = []row{
	{-2.5, -3, -2, -2, -2},
	{-1.5, -2, -1, -1, -2},
	{-0.5, -1, negZero, negZero, negZero},
	{negZero, negZero, negZero, negZero, negZero},
	{0, 0, 0, 0, 0},
	{0.5, 0, 1, 0, 0},
	{1.5, 1, 2, 1, 2},
	{2.5, 2, 3, 2, 2},
	{3.75, 3, 4, 3, 4},
	{-3.75, -4, -3, -3, -4},
	{8388607.5, 8388607, 8388608, 8388607, 8388608},
	{1e10, 1e10, 1e10, 1e10, 1e10},
	{float32(math.Inf(1)), float32(math.Inf(1)), float32(math.Inf(1)), float32(math.Inf(1)), float32(math.Inf(1))},
	{float32(math.Inf(-1)), float32(math.Inf(-1)), float32(math.Inf(-1)), float32(math.Inf(-1)), float32(math.Inf(-1))},
}

func same32(a, b float32) bool {
	if a != a || b != b {
		return a != a && b != b
	}
	return a == b && math.Signbit(float64(a)) == math.Signbit(float64(b))
}

func same64(a, b float64) bool {
	if a != a || b != b {
		return a != a && b != b
	}
	return a == b && math.Signbit(a) == math.Signbit(b)
}

func main() {
	bad := 0
	check32 := func(what string, x, got, want float32) {
		if !same32(got, want) {
			fmt.Println(what, x, "got", got, "want", want)
			bad++
		}
	}
	check64 := func(what string, x, got, want float64) {
		if !same64(got, want) {
			fmt.Println(what, x, "got", got, "want", want)
			bad++
		}
	}
	src32 := make([]float32, len(rows))
	src64 := make([]float64, len(rows))
	for i, r := range rows {
		check32("floor32", r.x, floor32(r.x), r.floor)
		check32("ceil32", r.x, ceil32(r.x), r.ceil)
		check32("trunc32", r.x, trunc32(r.x), r.trunc)
		check32("even32", r.x, even32(r.x), r.even)
		check64("floor64", float64(r.x), floor64(float64(r.x)), float64(r.floor))
		src32[i], src64[i] = r.x, float64(r.x)
	}
	nan := float32(math.NaN())
	check32("floor32", nan, floor32(nan), nan)
	check32("even32", nan, even32(nan), nan)
	d32 := make([]float32, len(rows))
	d64 := make([]float64, len(rows))
	floorAll32(d32, src32)
	for i, r := range rows {
		check32("floorAll32", r.x, d32[i], r.floor)
	}
	ceilAll32(d32, src32)
	for i, r := range rows {
		check32("ceilAll32", r.x, d32[i], r.ceil)
	}
	truncAll64(d64, src64)
	for i, r := range rows {
		check64("truncAll64", float64(r.x), d64[i], float64(r.trunc))
	}
	evenAll64(d64, src64)
	for i, r := range rows {
		check64("evenAll64", float64(r.x), d64[i], float64(r.even))
	}
	fmt.Println("rounding checks:", len(rows)*9+2, "bad:", bad)
}
