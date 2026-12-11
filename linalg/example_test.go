package linalg_test

import (
	"fmt"

	"github.com/Gaurav-Gosain/marmot/linalg"
)

// Multiply a 2x3 matrix by a 3x2 matrix. Matrices are row-major: the
// leading dimension of each is its number of columns.
func Example() {
	a := []float32{
		1, 2, 3,
		4, 5, 6,
	}
	b := []float32{
		7, 8,
		9, 10,
		11, 12,
	}
	c := make([]float32, 2*2)
	linalg.Sgemm(false, false, 2, 2, 3, 1, a, 3, b, 2, 0, c, 2)
	fmt.Println(c[0:2])
	fmt.Println(c[2:4])
	// Output:
	// [58 64]
	// [139 154]
}

// With transB set, Sgemm reads b as its transpose without a copy: here
// c = a aᵀ, the Gram matrix of the rows of a.
func ExampleSgemm_transpose() {
	a := []float32{
		1, 2, 3,
		4, 5, 6,
	}
	c := make([]float32, 2*2)
	linalg.Sgemm(false, true, 2, 2, 3, 1, a, 3, a, 3, 0, c, 2)
	fmt.Println(c)
	// Output: [14 32 32 77]
}

// With beta 1, Sgemm adds the product to c: c = alpha a b + c.
func ExampleSgemm_accumulate() {
	a := []float32{1, 2, 3, 4} // 2x2
	id := []float32{1, 0, 0, 1}
	c := []float32{10, 10, 10, 10}
	linalg.Sgemm(false, false, 2, 2, 2, 2, a, 2, id, 2, 1, c, 2)
	fmt.Println(c)
	// Output: [12 14 16 18]
}

// Dgemm is Sgemm for float64.
func ExampleDgemm() {
	a := []float64{1, 2, 3, 4}
	b := []float64{5, 6, 7, 8}
	c := make([]float64, 4)
	linalg.Dgemm(false, false, 2, 2, 2, 1, a, 2, b, 2, 0, c, 2)
	fmt.Println(c)
	// Output: [19 22 43 50]
}

// A matrix-vector product, and the product with the transpose of the
// matrix.
func ExampleSgemv() {
	a := []float32{
		1, 2, 3,
		4, 5, 6,
	}
	y := make([]float32, 2)
	linalg.Sgemv(false, 2, 3, 1, a, 3, []float32{1, 1, 1}, 0, y)
	yt := make([]float32, 3)
	linalg.Sgemv(true, 2, 3, 1, a, 3, []float32{1, 1}, 0, yt)
	fmt.Println(y, yt)
	// Output: [6 15] [5 7 9]
}

func ExampleSdot() {
	fmt.Println(linalg.Sdot([]float32{1, 2, 3}, []float32{4, 5, 6}))
	// Output: 32
}

func ExampleSaxpy() {
	x := []float32{1, 2, 3}
	y := []float32{10, 20, 30}
	linalg.Saxpy(2, x, y)
	fmt.Println(y)
	// Output: [12 24 36]
}

// Turn the scores of a model into probabilities that sum to 1.
func ExampleSoftmax() {
	x := []float32{1, 2, 3}
	linalg.Softmax(x)
	fmt.Printf("%.4f\n", x)
	// Output: [0.0900 0.2447 0.6652]
}

// Normalize a vector by its root mean square, then scale it by the weights
// w, as a LLaMA layer does.
func ExampleRMSNorm() {
	x := []float32{1, 2, 3, 4}
	w := []float32{1, 1, 1, 1}
	out := make([]float32, len(x))
	linalg.RMSNorm(out, x, w, 1e-6)
	fmt.Printf("%.4f\n", out)
	// Output: [0.3651 0.7303 1.0954 1.4606]
}

// Quantize 32 values to one Q8_0 block with QuantizeQ8_0, and read them
// back with DequantizeQ8_0. A value comes
// back within about half a step d of the scale.
func Example_quantize() {
	x := make([]float32, linalg.QK)
	for i := range x {
		x[i] = float32(i - 16)
	}
	q := make([]linalg.BlockQ8_0, 1)
	linalg.QuantizeQ8_0(q, x)
	back := make([]float32, len(x))
	linalg.DequantizeQ8_0(back, q)
	d := linalg.F16to32(q[0].D)
	var worst float32
	for i := range x {
		worst = max(worst, abs(back[i]-x[i]))
	}
	fmt.Printf("d=%.4f q=%v... max error %.4f\n", d, q[0].Qs[:3], worst)
	// Output: d=0.1260 q=[-127 -119 -111]... max error 0.0625
}

// Multiply activations by quantized weights, as a model with Q4_0 weights
// does. MatMulQ4_0 computes out = x wᵀ: each row of w is one output.
func Example_quantizedMatMul() {
	const k = linalg.QK
	weights := make([]float32, 2*k)
	for i := range k {
		weights[i] = 1                // row 0: all ones
		weights[k+i] = float32(i % 2) // row 1: 0, 1, 0, 1, ...
	}
	w := make([]linalg.BlockQ4_0, 2)
	linalg.QuantizeQ4_0(w, weights)
	x := make([]float32, k)
	for i := range x {
		x[i] = 1
	}
	out := make([]float32, 2)
	linalg.MatMulQ4_0(out, x, w, 1, 2, k)
	fmt.Printf("%.1f\n", out)
	// Output: [32.0 16.0]
}

// Convert to the IEEE float16 format of model files and back.
func ExampleF32to16() {
	h := linalg.F32to16(1.5)
	fmt.Printf("%#04x %v\n", h, linalg.F16to32(h))
	// Output: 0x3e00 1.5
}

func abs(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}
