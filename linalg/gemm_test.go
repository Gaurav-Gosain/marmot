package linalg

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// refGemm is the textbook product in float64.
func refGemm(transA, transB bool, m, n, k int, alpha float32, a []float32, lda int, b []float32, ldb int, beta float32, c []float32, ldc int) []float64 {
	out := make([]float64, m*n)
	for i := range m {
		for j := range n {
			s := 0.0
			for p := range k {
				var x, y float32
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
				s += float64(x) * float64(y)
			}
			v := float64(alpha) * s
			if beta != 0 {
				v += float64(beta) * float64(c[i*ldc+j])
			}
			out[i*n+j] = v
		}
	}
	return out
}

func randSlice(r *rand.Rand, n int) []float32 {
	s := make([]float32, n)
	for i := range s {
		s[i] = r.Float32()*2 - 1
	}
	return s
}

func TestSgemm(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	sizes := [][3]int{{1, 1, 1}, {1, 7, 3}, {5, 1, 9}, {6, 16, 1}, {7, 17, 5}, {13, 33, 257},
		{64, 64, 64}, {145, 50, 300}, {1, 300, 520}, {200, 3, 40}, {150, 3100, 20}, {31, 29, 600}}
	for _, sz := range sizes {
		m, n, k := sz[0], sz[1], sz[2]
		for _, tr := range [][2]bool{{false, false}, {false, true}, {true, false}, {true, true}} {
			for _, ab := range [][2]float32{{1, 0}, {0.5, 1}, {-2, 0.25}} {
				name := fmt.Sprintf("%dx%dx%d/tA=%v/tB=%v/alpha=%v/beta=%v", m, n, k, tr[0], tr[1], ab[0], ab[1])
				lda, ldb, ldc := k+3, n+1, n+2
				if tr[0] {
					lda = m + 3
				}
				if tr[1] {
					ldb = k + 1
				}
				ar, br := m, k
				if tr[0] {
					ar = k
				}
				if tr[1] {
					br = n
				}
				a, b, c := randSlice(r, ar*lda), randSlice(r, br*ldb), randSlice(r, m*ldc)
				if ab[1] == 0 {
					for i := range c {
						c[i] = float32(math.NaN()) // must not be read
					}
				}
				want := refGemm(tr[0], tr[1], m, n, k, ab[0], a, lda, b, ldb, ab[1], c, ldc)
				Sgemm(tr[0], tr[1], m, n, k, ab[0], a, lda, b, ldb, ab[1], c, ldc)
				tol := 1e-5 * math.Sqrt(float64(k)) * 4
				for i := range m {
					for j := range n {
						g, w := float64(c[i*ldc+j]), want[i*n+j]
						if math.Abs(g-w) > tol*(1+math.Abs(w)) || math.IsNaN(g) {
							t.Fatalf("%s: c[%d][%d] = %v, want %v", name, i, j, g, w)
						}
					}
					// The padding past column n is not written.
					for j := n; j < ldc && i < m-1; j++ {
						if v := c[i*ldc+j]; ab[1] != 0 && math.IsNaN(float64(v)) {
							t.Fatalf("%s: padding c[%d][%d] written", name, i, j)
						}
					}
				}
			}
		}
	}
}

func TestSgemmEdge(t *testing.T) {
	c := []float32{1, 2, 3, 4}
	Sgemm(false, false, 2, 2, 0, 1, nil, 1, nil, 2, 3, c, 2)
	if c[0] != 3 || c[3] != 12 {
		t.Errorf("k = 0: C = %v, want beta C", c)
	}
	Sgemm(false, false, 2, 2, 3, 0, make([]float32, 6), 3, make([]float32, 6), 2, 0, c, 2)
	if c[0] != 0 || c[3] != 0 {
		t.Errorf("alpha = 0, beta = 0: C = %v, want 0", c)
	}
	for _, f := range []func(){
		func() {
			Sgemm(false, false, 2, 2, 2, 1, make([]float32, 3), 2, make([]float32, 4), 2, 0, make([]float32, 4), 2)
		},
		func() {
			Sgemm(false, false, 2, 2, 2, 1, make([]float32, 4), 1, make([]float32, 4), 2, 0, make([]float32, 4), 2)
		},
		func() { Sgemm(false, false, -1, 2, 2, 1, nil, 2, nil, 2, 0, nil, 2) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("no panic for a bad argument")
				}
			}()
			f()
		}()
	}
}

var benchShapes = [][3]int{{256, 256, 256}, {1024, 1024, 1024}, {1, 4096, 4096}, {512, 4096, 4096}, {512, 11008, 4096}}

func BenchmarkSgemm(b *testing.B) {
	for _, s := range benchShapes {
		m, n, k := s[0], s[1], s[2]
		b.Run(fmt.Sprintf("%dx%dx%d", m, n, k), func(b *testing.B) {
			r := rand.New(rand.NewPCG(1, 2))
			a, w, c := randSlice(r, m*k), randSlice(r, n*k), make([]float32, m*n)
			b.SetBytes(0)
			for b.Loop() {
				// Weights stored n x k, as in a linear layer: C = A W^T.
				Sgemm(false, true, m, n, k, 1, a, k, w, k, 0, c, n)
			}
			b.ReportMetric(2*float64(m)*float64(n)*float64(k)*float64(b.N)/b.Elapsed().Seconds()/1e9, "GFLOP/s")
		})
	}
}
