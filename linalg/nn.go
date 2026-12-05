package linalg

import (
	"math"
	"unsafe"
)

// f32frombits and f32bits are math.Float32frombits and math.Float32bits in
// this package. marmot inlines across packages only in -release builds, and
// an out-of-line call keeps the exp and SiLU loops from vectorizing.
func f32frombits(b uint32) float32 { return *(*float32)(unsafe.Pointer(&b)) }

func f32bits(f float32) uint32 { return *(*uint32)(unsafe.Pointer(&f)) }

// expf returns e^x in float32 within 2 ulp for x in [-86.6, 88.7], 0 below
// that range (e^-86.6 is near the smallest normal float32), and +Inf above. It has no branches on the value, so loops
// over it vectorize. The method is Cephes expf: x = n ln 2 + r with |r| <=
// ln 2 / 2, a degree 6 polynomial for e^r, and 2^n built from its bits.
func expf(x float32) float32 {
	const (
		log2e = 1.44269504088896341
		ln2hi = 0.693359375
		ln2lo = -2.12194440e-4
		magic = 12582912 // 1.5 * 2^23: adding it rounds to an integer
	)
	c := min(max(x, -86.6), 88.72)
	t := c*log2e + magic
	n := t - magic
	r := c - n*ln2hi - n*ln2lo
	p := float32(1.9875691500e-4)
	p = p*r + 1.3981999507e-3
	p = p*r + 8.3334519073e-3
	p = p*r + 4.1665795894e-2
	p = p*r + 1.6666665459e-1
	p = p*r + 5.0000001201e-1
	p = p*r*r + r + 1
	// 2^n for n in [-125, 128] as 2^(n-1) times 2: n = 128 overflows to
	// +Inf through the multiplication. t is magic + n and the unit in the
	// last place of magic is 1, so the low bits of t hold n: no float to
	// integer conversion, which keeps the loops over expf vectorizable.
	ni := int32(f32bits(t)) - int32(f32bits(magic))
	s := f32frombits(uint32(ni+126) << 23)
	e := p * s * 2
	if x < -86.6 {
		e = 0
	}
	if x > 88.72 {
		e = f32frombits(0x7f800000) // +Inf
	}
	if x != x {
		e = x // NaN
	}
	return e
}

// Softmax sets x to softmax(x): e^(x_i - max) divided by the sum of those
// terms. An empty x is left as it is.
func Softmax(x []float32) {
	if len(x) == 0 {
		return
	}
	m := smax(x)
	s := sexpSub(x, m)
	Sscal(1/s, x)
}

//marmot:fastmath reassoc
//marmot:target x86-64-v3
func smax(x []float32) float32 {
	m := x[0]
	for _, v := range x[1:] {
		m = max(m, v)
	}
	return m
}

// sexpSub sets x_i = e^(x_i - m) and returns the sum of the new values. It
// has contract only: reassoc would let the compiler fold expf's rounding
// step (c*log2e + magic) - magic. The sum runs after, in ssum.
func sexpSub(x []float32, m float32) float32 {
	sexpSubIn(x, m)
	return ssum(x)
}

//marmot:fastmath contract
//marmot:target x86-64-v3
func sexpSubIn(x []float32, m float32) {
	for i, v := range x {
		x[i] = expf(v - m)
	}
}

// RMSNorm sets out_i = x_i w_i / sqrt(mean(x^2) + eps), the normalization of
// LLaMA and most recent LLMs. out may be x. It panics when the lengths differ.
func RMSNorm(out, x, w []float32, eps float32) {
	if len(out) != len(x) || len(w) != len(x) {
		panic("linalg: RMSNorm: length mismatch")
	}
	if len(x) == 0 {
		return
	}
	ss := sdot(x, x) / float32(len(x))
	smulScale(out, x, w, float32(1/math.Sqrt(float64(ss+eps))))
}

//marmot:fastmath contract
//marmot:target x86-64-v3
func smulScale(out, x, w []float32, s float32) {
	x, w = x[:len(out)], w[:len(out)]
	for i := range out {
		out[i] = x[i] * s * w[i]
	}
}

// LayerNorm sets out_i = (x_i - mean) / sqrt(var + eps) w_i + b_i. out may
// be x. It panics when the lengths differ.
func LayerNorm(out, x, w, b []float32, eps float32) {
	if len(out) != len(x) || len(w) != len(x) || len(b) != len(x) {
		panic("linalg: LayerNorm: length mismatch")
	}
	if len(x) == 0 {
		return
	}
	n := float32(len(x))
	mean := ssum(x) / n
	v := svarSum(x, mean) / n
	slayer(out, x, w, b, mean, float32(1/math.Sqrt(float64(v+eps))))
}

//marmot:fastmath reassoc
//marmot:target x86-64-v3
func ssum(x []float32) float32 {
	var s float32
	for _, v := range x {
		s += v
	}
	return s
}

//marmot:fastmath contract,reassoc
//marmot:target x86-64-v3
func svarSum(x []float32, mean float32) float32 {
	var s float32
	for _, v := range x {
		d := v - mean
		s += d * d
	}
	return s
}

//marmot:fastmath contract
//marmot:target x86-64-v3
func slayer(out, x, w, b []float32, mean, inv float32) {
	x, w, b = x[:len(out)], w[:len(out)], b[:len(out)]
	for i := range out {
		out[i] = (x[i]-mean)*inv*w[i] + b[i]
	}
}

// SiLU sets x_i = x_i / (1 + e^-x_i), the activation of LLaMA's feed-forward
// layers.
//
//marmot:fastmath contract
//marmot:target x86-64-v3
func SiLU(x []float32) {
	for i, v := range x {
		x[i] = v / (1 + expf(-v))
	}
}
