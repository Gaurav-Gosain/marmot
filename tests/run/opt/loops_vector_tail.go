// Rule V's vector candidates (MARMOT_LOOPS_VERSION=1): a nested loop of
// unknown trip count whose innermost loop steps through slices one element at
// a time is versioned, so the vectorizer gets a loop without check exits. The
// results must not change, and a bad bound must panic at the same index as
// the unversioned loop: the slow copy runs when the guard fails.
package main

import "fmt"

// gemm is numgo's blocked f32 loop: C += A @ B, blocks of 64.
func gemm(C, A, B []float32, M, N, K int) {
	const bs = 64
	for ii := 0; ii < M; ii += bs {
		iEnd := min(ii+bs, M)
		for jj := 0; jj < N; jj += bs {
			jEnd := min(jj+bs, N)
			for kk := 0; kk < K; kk += bs {
				kEnd := min(kk+bs, K)
				for i := ii; i < iEnd; i++ {
					cRow := C[i*N : i*N+N]
					aRow := A[i*K : i*K+K]
					for k := kk; k < kEnd; k++ {
						aik := aRow[k]
						bRow := B[k*N : k*N+N]
						for j := jj; j < jEnd; j++ {
							cRow[j] += aik * bRow[j]
						}
					}
				}
			}
		}
	}
}

// rows adds b to each of the rows of c over [lo, hi): hi may pass len(b).
func rows(c [][]int64, b []int64, lo, hi int) {
	for r := range c {
		row := c[r]
		for j := lo; j < hi; j++ {
			row[j] += b[j] * int64(r+1)
		}
	}
}

func sum(x []float32) float64 {
	s := 0.0
	for _, v := range x {
		s += float64(v)
	}
	return s
}

func main() {
	for _, n := range []int{1, 2, 3, 5, 31, 32, 33, 64, 65, 96, 127, 128, 130} {
		A := make([]float32, n*n)
		B := make([]float32, n*n)
		C := make([]float32, n*n)
		for i := range A {
			A[i] = float32(i%7) - 3
			B[i] = float32(i%5) * 0.5
		}
		gemm(C, A, B, n, n, n)
		fmt.Printf("gemm %d: %.1f %.1f\n", n, sum(C), C[n*n-1])
	}
	for _, t := range []int{0, 1, 3, 4, 63, 64, 100} {
		c := make([][]int64, 3)
		for r := range c {
			c[r] = make([]int64, 100)
		}
		b := make([]int64, 100)
		for j := range b {
			b[j] = int64(j)
		}
		rows(c, b, 100-t, 100)
		fmt.Println("rows", t, c[0][99], c[2][100-max(t, 1)])
	}
	defer func() { fmt.Println("recovered:", recover()) }()
	c := [][]int64{make([]int64, 70), make([]int64, 70)}
	b := make([]int64, 64)
	rows(c, b, 10, 66)
}
