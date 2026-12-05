package linalg

import (
	"runtime"
	"sync"
)

// Sdot returns the dot product of x and y. It panics when the lengths
// differ.
//
// Eight partial sums run side by side, and marmot may also reorder them
// (fastmath reassoc), so the result can differ from a sequential sum in the
// last bits.
func Sdot(x, y []float32) float32 {
	if len(x) != len(y) {
		panic("linalg: Sdot: length mismatch")
	}
	return sdot(x, y)
}

//marmot:fastmath contract,reassoc
//marmot:target x86-64-v3
func sdot(x, y []float32) float32 {
	var s [8]float32
	n := len(x) &^ 7
	y = y[:len(x)]
	for i := 0; i < n; i += 8 {
		xs, ys := x[i:i+8], y[i:i+8]
		for j := range 8 {
			s[j] += xs[j] * ys[j]
		}
	}
	t := ((s[0] + s[4]) + (s[1] + s[5])) + ((s[2] + s[6]) + (s[3] + s[7]))
	for i := n; i < len(x); i++ {
		t += x[i] * y[i]
	}
	return t
}

// Saxpy sets y = a x + y. It panics when the lengths differ.
func Saxpy(a float32, x, y []float32) {
	if len(x) != len(y) {
		panic("linalg: Saxpy: length mismatch")
	}
	saxpy(a, x, y)
}

//marmot:fastmath contract
//marmot:target x86-64-v3
func saxpy(a float32, x, y []float32) {
	y = y[:len(x)]
	for i, v := range x {
		y[i] += a * v
	}
}

// Sscal sets x = a x.
func Sscal(a float32, x []float32) {
	for i := range x {
		x[i] *= a
	}
}

// Sgemv computes y = alpha op(A) x + beta y for a row-major m x n float32
// matrix A, where op(A) is A, or its transpose when trans is set. x has the
// length of a row of op(A) and y the length of a column. With beta 0, y is
// not read.
func Sgemv(trans bool, m, n int, alpha float32, a []float32, lda int, x []float32, beta float32, y []float32) {
	if m < 0 || n < 0 {
		panic("linalg: negative dimension")
	}
	checkMat(false, m, n, a, lda, "a")
	rows, cols := m, n
	if trans {
		rows, cols = n, m
	}
	if len(x) < cols || len(y) < rows {
		panic("linalg: Sgemv: x or y too short")
	}
	x, y = x[:cols], y[:rows]
	if !trans {
		sgemvN(m, n, alpha, a, lda, x, beta, y)
		return
	}
	// y = alpha A^T x + beta y: a sum of the rows of A, scaled by x.
	sscaleC(1, len(y), beta, y, len(y))
	if alpha == 0 {
		return
	}
	for i := range m {
		if v := alpha * x[i]; v != 0 {
			saxpy(v, a[i*lda:i*lda+n], y)
		}
	}
}

// sgemvN is y = alpha A x + beta y: one dot product per row, split over
// goroutines by blocks of rows when the matrix is large.
func sgemvN(m, n int, alpha float32, a []float32, lda int, x []float32, beta float32, y []float32) {
	rows := func(i0, i1 int) {
		for i := i0; i < i1; i++ {
			d := alpha * sdot(a[i*lda:i*lda+n], x)
			if beta == 0 {
				y[i] = d
			} else {
				y[i] = beta*y[i] + d
			}
		}
	}
	workers := min(runtime.GOMAXPROCS(0), m*n/(1<<16))
	if workers <= 1 {
		rows(0, m)
		return
	}
	// Blocks of rows that are a multiple of 16, so that two goroutines do
	// not write one cache line of y.
	per := roundUp((m+workers-1)/workers, 16)
	var wg sync.WaitGroup
	for i0 := 0; i0 < m; i0 += per {
		i1 := min(i0+per, m)
		wg.Go(func() { rows(i0, i1) })
	}
	wg.Wait()
}
