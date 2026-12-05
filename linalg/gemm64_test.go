package linalg

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// refDgemm is the textbook product.
func refDgemm(transA, transB bool, m, n, k int, alpha float64, a []float64, lda int, b []float64, ldb int, beta float64, c []float64, ldc int) []float64 {
	out := make([]float64, m*n)
	for i := range m {
		for j := range n {
			s := 0.0
			for p := range k {
				var x, y float64
				if transA {
					x = a[p*lda+i]
				} else {
					x = a[i*lda+p]
				}
				if transB {
					y = b[j*ldb+p]
				} else {
					y = b[p*ldb+j]
				}
				s += x * y
			}
			v := alpha * s
			if beta != 0 {
				v += beta * c[i*ldc+j]
			}
			out[i*n+j] = v
		}
	}
	return out
}

func randSlice64(r *rand.Rand, n int) []float64 {
	s := make([]float64, n)
	for i := range s {
		s[i] = r.Float64()*2 - 1
	}
	return s
}

func TestDgemm(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	sizes := [][3]int{{1, 1, 1}, {1, 9, 5}, {6, 8, 1}, {7, 9, 5}, {13, 33, 257}, {73, 40, 300}, {150, 4100, 9}, {31, 29, 600}}
	for _, sz := range sizes {
		m, n, k := sz[0], sz[1], sz[2]
		for _, tr := range [][2]bool{{false, false}, {false, true}, {true, false}, {true, true}} {
			for _, ab := range [][2]float64{{1, 0}, {-2, 0.25}} {
				name := fmt.Sprintf("%dx%dx%d/tA=%v/tB=%v/alpha=%v/beta=%v", m, n, k, tr[0], tr[1], ab[0], ab[1])
				lda, ldb, ldc := k+3, n+1, n+2
				ar, br := m, k
				if tr[0] {
					lda, ar = m+3, k
				}
				if tr[1] {
					ldb, br = k+1, n
				}
				a, b, c := randSlice64(r, ar*lda), randSlice64(r, br*ldb), randSlice64(r, m*ldc)
				if ab[1] == 0 {
					for i := range c {
						c[i] = math.NaN() // must not be read
					}
				}
				want := refDgemm(tr[0], tr[1], m, n, k, ab[0], a, lda, b, ldb, ab[1], c, ldc)
				Dgemm(tr[0], tr[1], m, n, k, ab[0], a, lda, b, ldb, ab[1], c, ldc)
				tol := 1e-14 * math.Sqrt(float64(k)) * 4
				for i := range m {
					for j := range n {
						g, w := c[i*ldc+j], want[i*n+j]
						if math.Abs(g-w) > tol*(1+math.Abs(w)) || math.IsNaN(g) {
							t.Fatalf("%s: c[%d][%d] = %v, want %v", name, i, j, g, w)
						}
					}
				}
			}
		}
	}
}

func TestDdotDaxpyDgemv(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	for _, n := range []int{0, 1, 7, 8, 9, 100, 1001} {
		x, y := randSlice64(r, n), randSlice64(r, n)
		want := 0.0
		for i := range x {
			want += x[i] * y[i]
		}
		if got := Ddot(x, y); math.Abs(got-want) > 1e-13*(1+math.Abs(want)) {
			t.Errorf("Ddot n=%d = %v, want %v", n, got, want)
		}
		y0 := append([]float64(nil), y...)
		Daxpy(0.5, x, y)
		for i := range y {
			if w := y0[i] + 0.5*x[i]; math.Abs(y[i]-w) > 1e-15 {
				t.Fatalf("Daxpy n=%d: y[%d] = %v, want %v", n, i, y[i], w)
			}
		}
	}
	m, n := 37, 300
	a, x, xt := randSlice64(r, m*n), randSlice64(r, n), randSlice64(r, m)
	y, yt := make([]float64, m), make([]float64, n)
	Dgemv(false, m, n, 1.5, a, n, x, 0, y)
	Dgemv(true, m, n, 1.5, a, n, xt, 0, yt)
	for i := range m {
		s := 0.0
		for j := range n {
			s += a[i*n+j] * x[j]
		}
		if math.Abs(y[i]-1.5*s) > 1e-12 {
			t.Fatalf("Dgemv: y[%d] = %v, want %v", i, y[i], 1.5*s)
		}
	}
	for j := range n {
		s := 0.0
		for i := range m {
			s += a[i*n+j] * xt[i]
		}
		if math.Abs(yt[j]-1.5*s) > 1e-12 {
			t.Fatalf("Dgemv trans: y[%d] = %v, want %v", j, yt[j], 1.5*s)
		}
	}
}
