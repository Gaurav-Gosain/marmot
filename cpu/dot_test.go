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

// dotsV3 calls the expansions in a copy compiled for AVX2.
//
//marmot:target x86-64-v3
//go:noinline
func dotsV3(a *[32]uint8, s, b *[32]int8) ([8]int32, [8]int32) {
	return DotU8I8(a, b), DotI8(s, b)
}

// dotsBase calls them in baseline code.
//
//go:noinline
func dotsBase(a *[32]uint8, s, b *[32]int8) ([8]int32, [8]int32) {
	return DotU8I8(a, b), DotI8(s, b)
}

func checkDots(t *testing.T, a *[32]uint8, b *[32]int8) {
	t.Helper()
	var s [32]int8
	for i, v := range a {
		s[i] = int8(v)
	}
	wu, wi := refDotU8I8(a, b), refDotI8(&s, b)
	for _, c := range []struct {
		name string
		f    func(*[32]uint8, *[32]int8, *[32]int8) ([8]int32, [8]int32)
	}{{"x86-64-v3", dotsV3}, {"baseline", dotsBase}} {
		u, i := c.f(a, &s, b)
		if u != wu {
			t.Fatalf("%s: DotU8I8(%v, %v) = %v, want %v", c.name, *a, *b, u, wu)
		}
		if i != wi {
			t.Fatalf("%s: DotI8(%v, %v) = %v, want %v", c.name, s, *b, i, wi)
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
