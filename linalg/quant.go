package linalg

import (
	"math"
	"runtime"
	"sync"
)

// Quantized formats of llama.cpp (ggml/src/ggml-common.h: block_q8_0 and
// block_q4_0; the reference code is in ggml/src/ggml-quants.c). A block holds
// 32 values and one float16 scale d. The Go structs have the C layout (34
// and 18 bytes, alignment 2), so blocks read from a GGUF file can be used
// as they are.

// QK is the number of values in a quantized block.
const QK = 32

// BlockQ8_0 holds 32 values q_i d with q_i in [-127, 127].
type BlockQ8_0 struct {
	D  uint16 // the scale d, an IEEE float16
	Qs [QK]int8
}

// BlockQ4_0 holds 32 values (q_i - 8) d with q_i in [0, 15]. Byte j holds
// value j in its low 4 bits and value j+16 in its high 4 bits.
type BlockQ4_0 struct {
	D  uint16 // the scale d, an IEEE float16
	Qs [QK / 2]uint8
}

// F16to32 converts an IEEE float16 to float32 exactly.
func F16to32(h uint16) float32 {
	sign := uint32(h&0x8000) << 16
	exp := uint32(h>>10) & 0x1f
	mant := uint32(h & 0x3ff)
	switch {
	case exp == 0x1f: // Inf, NaN
		return math.Float32frombits(sign | 0x7f800000 | mant<<13)
	case exp != 0:
		return math.Float32frombits(sign | (exp+112)<<23 | mant<<13)
	case mant == 0:
		return math.Float32frombits(sign)
	}
	f := float32(mant) * (1.0 / (1 << 24)) // a subnormal: mant 2^-24
	if sign != 0 {
		f = -f
	}
	return f
}

// f16Table returns F16to32 of every float16, built on first use (256 KB):
// the dot kernels convert two scales per block of 32, and a load is cheaper
// than the branches of F16to32 (llama.cpp's ggml_table_f32_f16).
var f16Table = sync.OnceValue(func() *[1 << 16]float32 {
	t := new([1 << 16]float32)
	for h := range t {
		t[h] = F16to32(uint16(h))
	}
	return t
})

// F32to16 converts a float32 to the nearest IEEE float16 (ties to even).
func F32to16(f float32) uint16 {
	b := math.Float32bits(f)
	sign := uint16(b>>16) & 0x8000
	if b&0x7fffffff > 0x7f800000 {
		return sign | 0x7e00 // NaN
	}
	exp := int32(b>>23&0xff) - 127 + 15
	mant := b & 0x7fffff
	if exp >= 0x1f {
		return sign | 0x7c00 // too large: Inf
	}
	if exp <= 0 {
		if exp < -10 {
			return sign // below half the smallest subnormal
		}
		full := mant | 0x800000
		shift := uint32(14 - exp)
		r := full >> shift
		rem, half := full&(1<<shift-1), uint32(1)<<(shift-1)
		if rem > half || rem == half && r&1 == 1 {
			r++
		}
		return sign | uint16(r)
	}
	r := uint32(exp)<<10 | mant>>13
	if rem := mant & 0x1fff; rem > 0x1000 || rem == 0x1000 && r&1 == 1 {
		r++ // a carry into the exponent is right, up to Inf
	}
	return sign | uint16(r)
}

func checkBlocks(nx, nb int, name string) {
	if nx%QK != 0 {
		panic("linalg: " + name + ": length not a multiple of 32")
	}
	if nb < nx/QK {
		panic("linalg: " + name + ": too few blocks")
	}
}

// QuantizeQ8_0 stores x (a multiple of 32 values) in dst as llama.cpp's
// quantize_row_q8_0_ref does: d = max|x| / 127, q = round(x / d).
func QuantizeQ8_0(dst []BlockQ8_0, x []float32) {
	checkBlocks(len(x), len(dst), "QuantizeQ8_0")
	for i := range len(x) / QK {
		quantQ8(&dst[i], (*[QK]float32)(x[i*QK:]))
	}
}

func quantQ8(b *BlockQ8_0, x *[QK]float32) {
	var amax float32
	for _, v := range x {
		amax = max(amax, abs32(v))
	}
	d := amax / 127
	var id float32
	if d != 0 {
		id = 1 / d
	}
	b.D = F32to16(d)
	for j, v := range x {
		b.Qs[j] = int8(roundAway(v * id))
	}
}

// QuantizeQ4_0 stores x (a multiple of 32 values) in dst as llama.cpp's
// quantize_row_q4_0_ref does: d = -m / 8 for the value m of largest
// magnitude, q = min(15, trunc(x / d + 8.5)).
func QuantizeQ4_0(dst []BlockQ4_0, x []float32) {
	checkBlocks(len(x), len(dst), "QuantizeQ4_0")
	for i := range len(x) / QK {
		xs := (*[QK]float32)(x[i*QK:])
		var amax, m float32
		for _, v := range xs {
			if amax < abs32(v) {
				amax, m = abs32(v), v
			}
		}
		d := m / -8
		var id float32
		if d != 0 {
			id = 1 / d
		}
		b := &dst[i]
		b.D = F32to16(d)
		for j := range QK / 2 {
			x0 := min(15, int8(xs[j]*id+8.5))
			x1 := min(15, int8(xs[j+QK/2]*id+8.5))
			b.Qs[j] = uint8(x0) | uint8(x1)<<4
		}
	}
}

// DequantizeQ8_0 sets dst (a multiple of 32 values) from the blocks.
func DequantizeQ8_0(dst []float32, src []BlockQ8_0) {
	checkBlocks(len(dst), len(src), "DequantizeQ8_0")
	for i := range len(dst) / QK {
		d := F16to32(src[i].D)
		out := (*[QK]float32)(dst[i*QK:])
		for j, q := range src[i].Qs {
			out[j] = float32(q) * d
		}
	}
}

// DequantizeQ4_0 sets dst (a multiple of 32 values) from the blocks.
func DequantizeQ4_0(dst []float32, src []BlockQ4_0) {
	checkBlocks(len(dst), len(src), "DequantizeQ4_0")
	for i := range len(dst) / QK {
		d := F16to32(src[i].D)
		out := (*[QK]float32)(dst[i*QK:])
		for j, q := range src[i].Qs {
			out[j] = float32(int32(q&0x0f)-8) * d
			out[j+QK/2] = float32(int32(q>>4)-8) * d
		}
	}
}

// DotQ8_0 returns the dot product of two rows of Q8_0 blocks: the integer
// sum of each block pair times both scales, summed in float32 (llama.cpp's
// ggml_vec_dot_q8_0_q8_0).
func DotQ8_0(x, y []BlockQ8_0) float32 {
	if len(x) != len(y) {
		panic("linalg: DotQ8_0: length mismatch")
	}
	return dotQ8(x, y)
}

//marmot:target x86-64-v3
func dotQ8(x, y []BlockQ8_0) float32 {
	var s float32
	tab := f16Table()
	y = y[:len(x)]
	for i := range x {
		var si int32
		for j := range QK {
			si += int32(x[i].Qs[j]) * int32(y[i].Qs[j])
		}
		s += float32(si) * tab[x[i].D] * tab[y[i].D]
	}
	return s
}

// DotQ4_0Q8_0 returns the dot product of a row of Q4_0 blocks (weights) and
// a row of Q8_0 blocks (activations), as llama.cpp's ggml_vec_dot_q4_0_q8_0.
func DotQ4_0Q8_0(x []BlockQ4_0, y []BlockQ8_0) float32 {
	if len(x) != len(y) {
		panic("linalg: DotQ4_0Q8_0: length mismatch")
	}
	return dotQ4Q8(x, y)
}

// dotQ4Q8 keeps 8 lanes: lane l sums the products of elements 2l, 2l+1 (low
// nibbles) and 16+2l, 17+2l (high nibbles) of a block, scaled into a float32
// accumulator. That shape vectorizes to one 8-lane multiply-add per block.
//
//marmot:fastmath contract,reassoc
//marmot:target x86-64-v3
func dotQ4Q8(x []BlockQ4_0, y []BlockQ8_0) float32 {
	tab := f16Table()
	y = y[:len(x)]
	var acc [8]float32
	for i := range x {
		a, b := &x[i].Qs, &y[i].Qs
		d := tab[x[i].D] * tab[y[i].D]
		for l := range 8 {
			lo0, lo1 := int32(a[2*l]&0x0f)-8, int32(a[2*l+1]&0x0f)-8
			hi0, hi1 := int32(a[2*l]>>4)-8, int32(a[2*l+1]>>4)-8
			p := lo0*int32(b[2*l]) + lo1*int32(b[2*l+1]) + hi0*int32(b[QK/2+2*l]) + hi1*int32(b[QK/2+2*l+1])
			acc[l] += float32(p) * d
		}
	}
	return ((acc[0] + acc[4]) + (acc[1] + acc[5])) + ((acc[2] + acc[6]) + (acc[3] + acc[7]))
}

// MatMulQ4_0 sets out = x W^T for float32 activations x (m rows of k
// values, k a multiple of 32) and Q4_0 weights w (n rows of k/32 blocks):
// out is m x n, row-major. The rows of x are quantized to Q8_0 first, as
// llama.cpp does on the CPU. Rows of W are split over goroutines.
func MatMulQ4_0(out []float32, x []float32, w []BlockQ4_0, m, n, k int) {
	matMulQ(out, x, m, n, k, len(w), func(j int, xq []BlockQ8_0) float32 {
		nb := k / QK
		return dotQ4Q8(w[j*nb:(j+1)*nb], xq)
	})
}

// MatMulQ8_0 is MatMulQ4_0 for Q8_0 weights.
func MatMulQ8_0(out []float32, x []float32, w []BlockQ8_0, m, n, k int) {
	matMulQ(out, x, m, n, k, len(w), func(j int, xq []BlockQ8_0) float32 {
		nb := k / QK
		return dotQ8(w[j*nb:(j+1)*nb], xq)
	})
}

func matMulQ(out, x []float32, m, n, k, nw int, dot func(j int, xq []BlockQ8_0) float32) {
	if m < 0 || n < 0 || k < 0 || k%QK != 0 {
		panic("linalg: quantized matmul: bad dimensions (k must be a multiple of 32)")
	}
	nb := k / QK
	if len(x) < m*k || len(out) < m*n || nw < n*nb {
		panic("linalg: quantized matmul: slice too short")
	}
	xq := make([]BlockQ8_0, m*nb)
	for i := range m {
		QuantizeQ8_0(xq[i*nb:(i+1)*nb], x[i*k:(i+1)*k])
	}
	cols := func(j0, j1 int) {
		// Each weight row is read once per row of x while it is in cache.
		for j := j0; j < j1; j++ {
			for i := range m {
				out[i*n+j] = dot(j, xq[i*nb:(i+1)*nb])
			}
		}
	}
	workers := min(runtime.GOMAXPROCS(0), n/16)
	if workers <= 1 || m*n*k < 1<<18 {
		cols(0, n)
		return
	}
	per := roundUp((n+workers-1)/workers, 16)
	var wg sync.WaitGroup
	for j0 := 0; j0 < n; j0 += per {
		j1 := min(j0+per, n)
		wg.Go(func() { cols(j0, j1) })
	}
	wg.Wait()
}

func abs32(v float32) float32 { return f32frombits(f32bits(v) &^ (1 << 31)) }

// roundAway rounds half away from zero, as C's roundf.
func roundAway(v float32) float32 { return float32(math.Round(float64(v))) }
