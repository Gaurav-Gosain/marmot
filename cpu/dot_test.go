package cpu

import (
	"math/rand/v2"
	"testing"
)

// The reference results are copies of the Go bodies of DotU8I8 and DotI8:
// marmot expands calls to those, so the test compares the expansion
// with the definition.

func refDotU8I8(a *[32]uint8, b *[32]int8) [8]int32 {
	var r [8]int32
	for l := range 8 {
		r[l] = sat16(int32(a[2*l])*int32(b[2*l])+int32(a[2*l+1])*int32(b[2*l+1])) +
			sat16(int32(a[16+2*l])*int32(b[16+2*l])+int32(a[17+2*l])*int32(b[17+2*l]))
	}
	return r
}

func refDotI8(a, b *[32]int8) [8]int32 {
	var r [8]int32
	for l := range 8 {
		r[l] = int32(a[2*l])*int32(b[2*l]) + int32(a[2*l+1])*int32(b[2*l+1]) +
			int32(a[16+2*l])*int32(b[16+2*l]) + int32(a[17+2*l])*int32(b[17+2*l])
	}
	return r
}

type dotOut struct {
	u, i   [8]int32
	au, ai [8]float32
}

// dotsV3 calls the expansions in a copy compiled for AVX2. The results go
// out through a pointer: a //marmot:target function that returns two
// [8]int32 does not build at -O 2 (the dispatch's musttail call).
//
//marmot:target x86-64-v3
//go:noinline
func dotsV3(a *[32]uint8, s, b *[32]int8, scale float32, o *dotOut) {
	o.u, o.i = DotU8I8(a, b), DotI8(s, b)
	DotU8I8Acc(&o.au, a, b, scale)
	DotI8Acc(&o.ai, s, b, scale)
}

// dotsBase calls them in baseline code.
//
//go:noinline
func dotsBase(a *[32]uint8, s, b *[32]int8, scale float32, o *dotOut) {
	o.u, o.i = DotU8I8(a, b), DotI8(s, b)
	DotU8I8Acc(&o.au, a, b, scale)
	DotI8Acc(&o.ai, s, b, scale)
}

func checkDots(t *testing.T, a *[32]uint8, b *[32]int8) {
	t.Helper()
	var s [32]int8
	for i, v := range a {
		s[i] = int8(v)
	}
	const scale = 0.37
	start := [8]float32{0, 1, -2, 3.5, 1e6, -1e-3, 7, 0.25}
	var want dotOut
	want.u, want.i = refDotU8I8(a, b), refDotI8(&s, b)
	want.au, want.ai = start, start
	for l := range 8 {
		want.au[l] += float32(want.u[l]) * scale
		want.ai[l] += float32(want.i[l]) * scale
	}
	for _, c := range []struct {
		name string
		f    func(*[32]uint8, *[32]int8, *[32]int8, float32, *dotOut)
	}{{"x86-64-v3", dotsV3}, {"baseline", dotsBase}} {
		got := dotOut{au: start, ai: start}
		c.f(a, &s, b, scale, &got)
		if got.u != want.u {
			t.Fatalf("%s: DotU8I8(%v, %v) = %v, want %v", c.name, *a, *b, got.u, want.u)
		}
		if got.i != want.i {
			t.Fatalf("%s: DotI8(%v, %v) = %v, want %v", c.name, s, *b, got.i, want.i)
		}
		if got.au != want.au || got.ai != want.ai {
			t.Fatalf("%s: DotU8I8Acc, DotI8Acc = %v, %v, want %v, %v", c.name, got.au, got.ai, want.au, want.ai)
		}
	}
}

func TestDots(t *testing.T) {
	// Every pair of the extreme values, in every position: this includes
	// the pairs that saturate (255 * -128 twice) and -128 * -128.
	edges := []uint8{0, 1, 127, 128, 129, 254, 255}
	for _, x := range edges {
		for _, y := range edges {
			var a [32]uint8
			var b [32]int8
			for i := range a {
				a[i] = x
				b[i] = int8(y)
				if i%3 == 1 {
					a[i], b[i] = y, int8(x)
				}
			}
			checkDots(t, &a, &b)
		}
	}
	r := rand.New(rand.NewPCG(7, 8))
	for range 20000 {
		var a [32]uint8
		var b [32]int8
		for i := range a {
			a[i] = uint8(r.Uint32())
			b[i] = int8(r.Uint32())
			if r.IntN(4) == 0 {
				a[i] = edges[r.IntN(len(edges))]
			}
			if r.IntN(4) == 0 {
				b[i] = int8(edges[r.IntN(len(edges))])
			}
		}
		checkDots(t, &a, &b)
	}
}

func TestDotNil(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("DotI8 with a nil pointer did not panic")
		}
	}()
	var b [32]int8
	DotI8(nil, &b)
}

func FuzzDots(f *testing.F) {
	f.Add(make([]byte, 64))
	f.Fuzz(func(t *testing.T, in []byte) {
		if len(in) < 64 {
			return
		}
		var a [32]uint8
		var b [32]int8
		for i := range a {
			a[i], b[i] = in[i], int8(in[32+i])
		}
		checkDots(t, &a, &b)
	})
}
