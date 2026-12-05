package linalg

import (
	"math"
	"math/rand/v2"
	"testing"
	"unsafe"
)

func TestSdotSaxpyGemv(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	for _, n := range []int{0, 1, 7, 8, 9, 31, 1000} {
		x, y := randSlice(r, n), randSlice(r, n)
		want := 0.0
		for i := range x {
			want += float64(x[i]) * float64(y[i])
		}
		if got := Sdot(x, y); math.Abs(float64(got)-want) > 1e-5*float64(n+1) {
			t.Errorf("Sdot n=%d: %v, want %v", n, got, want)
		}
		y2 := append([]float32(nil), y...)
		Saxpy(-0.5, x, y2)
		for i := range y2 {
			if w := y[i] - 0.5*x[i]; math.Abs(float64(y2[i]-w)) > 1e-6 {
				t.Fatalf("Saxpy n=%d [%d]: %v, want %v", n, i, y2[i], w)
			}
		}
	}
	for _, sz := range [][2]int{{1, 1}, {3, 5}, {64, 33}, {300, 1000}, {1000, 300}} {
		m, n := sz[0], sz[1]
		for _, trans := range []bool{false, true} {
			lda := n + 2
			a := randSlice(r, m*lda)
			xn, yn := n, m
			if trans {
				xn, yn = m, n
			}
			x, y := randSlice(r, xn), randSlice(r, yn)
			// As a 1-row or 1-column GEMM against the reference.
			var want []float64
			if trans {
				want = refGemm(true, false, n, 1, m, 2, a, lda, x, 1, 0.5, y, 1)
			} else {
				want = refGemm(false, false, m, 1, n, 2, a, lda, x, 1, 0.5, y, 1)
			}
			Sgemv(trans, m, n, 2, a, lda, x, 0.5, y)
			for i := range y {
				if math.Abs(float64(y[i])-want[i]) > 1e-4*(1+math.Abs(want[i])) {
					t.Fatalf("Sgemv %dx%d trans=%v [%d]: %v, want %v", m, n, trans, i, y[i], want[i])
				}
			}
		}
	}
}

func TestExpf(t *testing.T) {
	var worst float64
	for x := float32(-86.6); x < 88.7; x += 0.0137 {
		got, want := float64(expf(x)), math.Exp(float64(x))
		if e := math.Abs(got-want) / want; e > worst {
			worst = e
		}
	}
	if worst > 3e-7 {
		t.Errorf("expf: largest relative error %g", worst)
	}
	for _, c := range []struct{ x, want float32 }{{0, 1}, {-100, 0}, {100, float32(math.Inf(1))}} {
		if got := expf(c.x); got != c.want {
			t.Errorf("expf(%v) = %v, want %v", c.x, got, c.want)
		}
	}
	if nan := float32(math.NaN()); expf(nan) == expf(nan) {
		t.Error("expf(NaN) is not NaN")
	}
}

// TestExpfLoop checks expf inlined into the vectorized loop of sexpSubIn,
// which marmot compiles with fastmath contract, against the scalar expf.
func TestExpfLoop(t *testing.T) {
	var x []float32
	for v := float32(-100); v < 100; v += 0.0371 {
		x = append(x, v)
	}
	inf := float32(math.Inf(1))
	x = append(x, -86.6, 88.72, 88.8, -inf, inf, float32(math.NaN()))
	want := make([]float32, len(x))
	for i, v := range x {
		want[i] = expf(v)
	}
	sexpSubIn(x, 0)
	for i, got := range x {
		w := want[i]
		if w != w {
			if got == got {
				t.Errorf("element %d: got %v, want NaN", i, got)
			}
			continue
		}
		if math.Abs(float64(got-w)) > 2e-7*float64(w) {
			t.Errorf("element %d: got %v, want %v", i, got, w)
		}
	}
}

func TestSoftmaxNorms(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	x := randSlice(r, 1000)
	for i := range x {
		x[i] *= 20
	}
	y := append([]float32(nil), x...)
	Softmax(y)
	mx := math.Inf(-1)
	for _, v := range x {
		mx = math.Max(mx, float64(v))
	}
	sum := 0.0
	for _, v := range x {
		sum += math.Exp(float64(v) - mx)
	}
	for i := range x {
		if w := math.Exp(float64(x[i])-mx) / sum; math.Abs(float64(y[i])-w) > 1e-6+1e-5*w {
			t.Fatalf("Softmax [%d]: %v, want %v", i, y[i], w)
		}
	}
	w, b := randSlice(r, len(x)), randSlice(r, len(x))
	out := make([]float32, len(x))
	RMSNorm(out, x, w, 1e-5)
	ss := 0.0
	for _, v := range x {
		ss += float64(v) * float64(v)
	}
	inv := 1 / math.Sqrt(ss/float64(len(x))+1e-5)
	for i := range x {
		if want := float64(x[i]) * inv * float64(w[i]); math.Abs(float64(out[i])-want) > 1e-5*(1+math.Abs(want)) {
			t.Fatalf("RMSNorm [%d]: %v, want %v", i, out[i], want)
		}
	}
	LayerNorm(out, x, w, b, 1e-5)
	mean, vr := 0.0, 0.0
	for _, v := range x {
		mean += float64(v)
	}
	mean /= float64(len(x))
	for _, v := range x {
		vr += (float64(v) - mean) * (float64(v) - mean)
	}
	inv = 1 / math.Sqrt(vr/float64(len(x))+1e-5)
	for i := range x {
		if want := (float64(x[i])-mean)*inv*float64(w[i]) + float64(b[i]); math.Abs(float64(out[i])-want) > 1e-5*(1+math.Abs(want)) {
			t.Fatalf("LayerNorm [%d]: %v, want %v", i, out[i], want)
		}
	}
	s := []float32{-3, 0, 2}
	SiLU(s)
	for i, v := range []float64{-3, 0, 2} {
		if want := v / (1 + math.Exp(-v)); math.Abs(float64(s[i])-want) > 1e-6 {
			t.Errorf("SiLU(%v) = %v, want %v", v, s[i], want)
		}
	}
}

func TestF16(t *testing.T) {
	// Every float16 converts to float32 and back to itself.
	for h := range 1 << 16 {
		f := F16to32(uint16(h))
		if f != f {
			continue
		}
		if back := F32to16(f); back != uint16(h) {
			t.Fatalf("F32to16(F16to32(%#04x) = %v) = %#04x", h, f, back)
		}
	}
	for _, c := range []struct {
		f float32
		h uint16
	}{{1, 0x3c00}, {-2, 0xc000}, {65504, 0x7bff}, {65520, 0x7c00}, {1e-8, 0}, {5.960464477539063e-08, 1}, {0.1, 0x2e66}} {
		if got := F32to16(c.f); got != c.h {
			t.Errorf("F32to16(%v) = %#04x, want %#04x", c.f, got, c.h)
		}
	}
}

func TestQuant(t *testing.T) {
	if unsafe.Sizeof(BlockQ8_0{}) != 34 || unsafe.Sizeof(BlockQ4_0{}) != 18 {
		t.Fatalf("block sizes %d and %d, want llama.cpp's 34 and 18", unsafe.Sizeof(BlockQ8_0{}), unsafe.Sizeof(BlockQ4_0{}))
	}
	r := rand.New(rand.NewPCG(13, 14))
	const k = 256
	x := randSlice(r, k)
	q8 := make([]BlockQ8_0, k/QK)
	q4 := make([]BlockQ4_0, k/QK)
	QuantizeQ8_0(q8, x)
	QuantizeQ4_0(q4, x)
	d8, d4 := make([]float32, k), make([]float32, k)
	DequantizeQ8_0(d8, q8)
	DequantizeQ4_0(d4, q4)
	for i := range x {
		if math.Abs(float64(d8[i]-x[i])) > 1.0/127 {
			t.Fatalf("Q8_0 round trip [%d]: %v, want %v", i, d8[i], x[i])
		}
		if math.Abs(float64(d4[i]-x[i])) > 1.0/8+1e-3 {
			t.Fatalf("Q4_0 round trip [%d]: %v, want %v", i, d4[i], x[i])
		}
	}
	// The dot products equal the float dot of the dequantized values.
	y := randSlice(r, k)
	yq := make([]BlockQ8_0, k/QK)
	QuantizeQ8_0(yq, y)
	dy := make([]float32, k)
	DequantizeQ8_0(dy, yq)
	var w8, w4 float64
	for i := range dy {
		w8 += float64(d8[i]) * float64(dy[i])
		w4 += float64(d4[i]) * float64(dy[i])
	}
	if got := DotQ8_0(q8, yq); math.Abs(float64(got)-w8) > 1e-4 {
		t.Errorf("DotQ8_0 = %v, want %v", got, w8)
	}
	if got := DotQ4_0Q8_0(q4, yq); math.Abs(float64(got)-w4) > 1e-4 {
		t.Errorf("DotQ4_0Q8_0 = %v, want %v", got, w4)
	}
	// A known block, by hand: values 0..31 scaled.
	var b [QK]float32
	for i := range b {
		b[i] = float32(i) - 16
	}
	var one [1]BlockQ4_0
	QuantizeQ4_0(one[:], b[:])
	if d := F16to32(one[0].D); d != 2 { // the largest magnitude is -16: d = -16 / -8
		t.Errorf("Q4_0 scale %v, want 2", d)
	}
	if one[0].Qs[0] != 0x00|0x8<<4 { // -16/2+8 = 0 low, 0/2+8 = 8 high
		t.Errorf("Q4_0 byte 0 = %#02x, want 0x80", one[0].Qs[0])
	}
}

func TestMatMulQ(t *testing.T) {
	r := rand.New(rand.NewPCG(15, 16))
	for _, sz := range [][3]int{{1, 5, 32}, {3, 70, 64}, {4, 300, 256}} {
		m, n, k := sz[0], sz[1], sz[2]
		x, wf := randSlice(r, m*k), randSlice(r, n*k)
		w4 := make([]BlockQ4_0, n*k/QK)
		w8 := make([]BlockQ8_0, n*k/QK)
		QuantizeQ4_0(w4, wf)
		QuantizeQ8_0(w8, wf)
		out4, out8 := make([]float32, m*n), make([]float32, m*n)
		MatMulQ4_0(out4, x, w4, m, n, k)
		MatMulQ8_0(out8, x, w8, m, n, k)
		xq := make([]BlockQ8_0, k/QK)
		for i := range m {
			QuantizeQ8_0(xq, x[i*k:(i+1)*k])
			for j := range n {
				nb := k / QK
				if want := DotQ4_0Q8_0(w4[j*nb:(j+1)*nb], xq); out4[i*n+j] != want {
					t.Fatalf("MatMulQ4_0 %v [%d][%d]: %v, want %v", sz, i, j, out4[i*n+j], want)
				}
				if want := DotQ8_0(w8[j*nb:(j+1)*nb], xq); out8[i*n+j] != want {
					t.Fatalf("MatMulQ8_0 %v [%d][%d]: %v, want %v", sz, i, j, out8[i*n+j], want)
				}
			}
		}
	}
}
