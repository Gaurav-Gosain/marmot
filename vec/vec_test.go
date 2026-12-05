package vec

import (
	"math"
	"math/rand/v2"
	"testing"
)

func rnd4(r *rand.Rand) Mat4 {
	var m Mat4
	for c := range m {
		for i := range m[c] {
			m[c][i] = r.Float32()*2 - 1
		}
	}
	return m
}

// refMul is the textbook product of column-major matrices, in float64.
func refMul(a, b [][]float64, n int) [][]float64 {
	out := make([][]float64, n)
	for c := range n {
		out[c] = make([]float64, n)
		for r := range n {
			for k := range n {
				out[c][r] += a[k][r] * b[c][k]
			}
		}
	}
	return out
}

func m4f64(m Mat4) [][]float64 {
	out := make([][]float64, 4)
	for c := range 4 {
		out[c] = []float64{float64(m[c][0]), float64(m[c][1]), float64(m[c][2]), float64(m[c][3])}
	}
	return out
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol*(1+math.Abs(b)) }

func TestMat4Mul(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 1000 {
		a, b := rnd4(r), rnd4(r)
		got, want := a.Mul(b), refMul(m4f64(a), m4f64(b), 4)
		for c := range 4 {
			for i := range 4 {
				if !near(float64(got[c][i]), want[c][i], 1e-5) {
					t.Fatalf("Mul: [%d][%d] = %v, want %v", c, i, got[c][i], want[c][i])
				}
			}
		}
		v := Vec4{r.Float32(), r.Float32(), r.Float32(), r.Float32()}
		mv := a.MulVec(v)
		for i := range 4 {
			w := 0.0
			for k := range 4 {
				w += float64(a[k][i]) * float64(v[k])
			}
			if !near(float64(mv[i]), w, 1e-5) {
				t.Fatalf("MulVec: [%d] = %v, want %v", i, mv[i], w)
			}
		}
	}
}

func TestMat3Mat2Mul(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 200 {
		a4, b4 := rnd4(r), rnd4(r)
		a := Mat3{a4[0].Vec3(), a4[1].Vec3(), a4[2].Vec3()}
		b := Mat3{b4[0].Vec3(), b4[1].Vec3(), b4[2].Vec3()}
		// The product of the upper-left blocks, padded with zeros.
		pa, pb := Mat4{a[0].Vec4(0), a[1].Vec4(0), a[2].Vec4(0)}, Mat4{b[0].Vec4(0), b[1].Vec4(0), b[2].Vec4(0)}
		want := pa.Mul(pb)
		got := a.Mul(b)
		for c := range 3 {
			for i := range 3 {
				if !near(float64(got[c][i]), float64(want[c][i]), 1e-5) {
					t.Fatalf("Mat3.Mul [%d][%d] = %v, want %v", c, i, got[c][i], want[c][i])
				}
			}
		}
		a2 := Mat2{{a[0][0], a[0][1]}, {a[1][0], a[1][1]}}
		b2 := Mat2{{b[0][0], b[0][1]}, {b[1][0], b[1][1]}}
		g2 := a2.Mul(b2)
		w2 := refMul([][]float64{{float64(a2[0][0]), float64(a2[0][1])}, {float64(a2[1][0]), float64(a2[1][1])}},
			[][]float64{{float64(b2[0][0]), float64(b2[0][1])}, {float64(b2[1][0]), float64(b2[1][1])}}, 2)
		for c := range 2 {
			for i := range 2 {
				if !near(float64(g2[c][i]), w2[c][i], 1e-5) {
					t.Fatalf("Mat2.Mul [%d][%d] = %v, want %v", c, i, g2[c][i], w2[c][i])
				}
			}
		}
	}
}

func TestInverse(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	id4, id3, id2 := Mat4Identity(), Mat3Identity(), Mat2Identity()
	for range 500 {
		m := rnd4(r).Add(id4.Scale(4)) // well conditioned
		inv, ok := m.Inverse()
		if !ok {
			t.Fatal("Mat4.Inverse: singular")
		}
		p := m.Mul(inv)
		for c := range 4 {
			for i := range 4 {
				if !near(float64(p[c][i]), float64(id4[c][i]), 1e-4) {
					t.Fatalf("Mat4: m * inverse [%d][%d] = %v", c, i, p[c][i])
				}
			}
		}
		if d := m.Det() * inv.Det(); !near(float64(d), 1, 1e-4) {
			t.Fatalf("Mat4: det(m) det(inverse) = %v", d)
		}
		m3 := Mat3{m[0].Vec3(), m[1].Vec3(), m[2].Vec3()}
		i3, ok := m3.Inverse()
		if !ok {
			t.Fatal("Mat3.Inverse: singular")
		}
		p3 := m3.Mul(i3)
		for c := range 3 {
			for i := range 3 {
				if !near(float64(p3[c][i]), float64(id3[c][i]), 1e-4) {
					t.Fatalf("Mat3: m * inverse [%d][%d] = %v", c, i, p3[c][i])
				}
			}
		}
		m2 := Mat2{{m[0][0], m[0][1]}, {m[1][0], m[1][1]}}
		i2, ok := m2.Inverse()
		if !ok {
			t.Fatal("Mat2.Inverse: singular")
		}
		p2 := m2.Mul(i2)
		for c := range 2 {
			for i := range 2 {
				if !near(float64(p2[c][i]), float64(id2[c][i]), 1e-4) {
					t.Fatalf("Mat2: m * inverse [%d][%d] = %v", c, i, p2[c][i])
				}
			}
		}
	}
	if _, ok := (Mat4{}).Inverse(); ok {
		t.Error("Mat4{}.Inverse: ok")
	}
	if _, ok := (Mat3{}).Inverse(); ok {
		t.Error("Mat3{}.Inverse: ok")
	}
	if _, ok := (Mat2{}).Inverse(); ok {
		t.Error("Mat2{}.Inverse: ok")
	}
}

func TestVec(t *testing.T) {
	x, y, z := Vec3{1, 0, 0}, Vec3{0, 1, 0}, Vec3{0, 0, 1}
	if x.Cross(y) != z || y.Cross(z) != x || z.Cross(x) != y {
		t.Errorf("Cross: x y = %v, y z = %v, z x = %v", x.Cross(y), y.Cross(z), z.Cross(x))
	}
	if d := (Vec4{1, 2, 3, 4}).Dot(Vec4{5, 6, 7, 8}); d != 70 {
		t.Errorf("Vec4.Dot = %v, want 70", d)
	}
	if l := (Vec3{3, 4, 12}).Len(); l != 13 {
		t.Errorf("Vec3.Len = %v, want 13", l)
	}
	if v := (Vec2{0, 0}).Lerp(Vec2{4, 8}, 0.25); v != (Vec2{1, 2}) {
		t.Errorf("Vec2.Lerp = %v", v)
	}
	if c := (Vec2{1, 0}).Cross(Vec2{0, 1}); c != 1 {
		t.Errorf("Vec2.Cross = %v, want 1", c)
	}
	m := Mat4{{1, 2, 3, 4}, {5, 6, 7, 8}, {9, 10, 11, 12}, {13, 14, 15, 16}}
	if m.At(1, 2) != 10 || m.Row(1) != (Vec4{2, 6, 10, 14}) || m.Transpose().Transpose() != m {
		t.Errorf("At, Row or Transpose: %v %v", m.At(1, 2), m.Row(1))
	}
	if h := m.Hadamard(Mat4Identity()); h != (Mat4{{1}, {0, 6}, {0, 0, 11}, {0, 0, 0, 16}}) {
		t.Errorf("Hadamard = %v", h)
	}
}

func TestTransforms(t *testing.T) {
	p := Vec4{1, 2, 3, 1}
	if q := Mat4Translate(Vec3{10, 20, 30}).MulVec(p); q != (Vec4{11, 22, 33, 1}) {
		t.Errorf("Translate: %v", q)
	}
	if q := Mat4Scale(Vec3{2, 3, 4}).MulVec(p); q != (Vec4{2, 6, 12, 1}) {
		t.Errorf("Scale: %v", q)
	}
	q := Mat4Rotate(math.Pi/2, Vec3{0, 0, 1}).MulVec(Vec4{1, 0, 0, 1})
	if !near(float64(q[0]), 0, 1e-6) || !near(float64(q[1]), 1, 1e-6) {
		t.Errorf("Rotate z by 90 degrees: x goes to %v, want y", q)
	}
	v := Mat4LookAt(Vec3{0, 0, 5}, Vec3{}, Vec3{0, 1, 0})
	if q := v.MulVec(Vec4{0, 0, 0, 1}); !near(float64(q[2]), -5, 1e-6) {
		t.Errorf("LookAt: origin at %v, want z = -5", q)
	}
	pr := Mat4Perspective(math.Pi/2, 1, 1, 100)
	for _, c := range []struct{ z, depth float32 }{{-1, 0}, {-100, 1}} {
		q := pr.MulVec(Vec4{0, 0, c.z, 1})
		if d := q[2] / q[3]; !near(float64(d), float64(c.depth), 1e-5) {
			t.Errorf("Perspective: z %v gives depth %v, want %v", c.z, d, c.depth)
		}
	}
	o := Mat4Ortho(-2, 2, -1, 1, 1, 11)
	if q := o.MulVec(Vec4{2, 1, -11, 1}); !near(float64(q[0]), 1, 1e-6) || !near(float64(q[1]), 1, 1e-6) || !near(float64(q[2]), 1, 1e-6) {
		t.Errorf("Ortho: corner goes to %v, want (1, 1, 1)", q)
	}
}

func TestFloat64(t *testing.T) {
	a := Mat4d{{2, 1, 0, 3}, {1, 3, 1, 0}, {0, 1, 4, 1}, {1, 0, 1, 5}}
	inv, ok := a.Inverse()
	if !ok {
		t.Fatal("Mat4d.Inverse: singular")
	}
	p := a.Mul(inv)
	id := Mat4dIdentity()
	for c := range 4 {
		for i := range 4 {
			if math.Abs(p[c][i]-id[c][i]) > 1e-12 {
				t.Fatalf("Mat4d: m * inverse [%d][%d] = %v", c, i, p[c][i])
			}
		}
	}
	if (Vec3d{1, 0, 0}).Cross(Vec3d{0, 1, 0}) != (Vec3d{0, 0, 1}) {
		t.Error("Vec3d.Cross")
	}
}

var (
	sinkM4  Mat4
	sinkV4  Vec4
	sinkV3  Vec3
	sinkF   float32
	sinkM4d Mat4d
	sinkV4d Vec4d
	sinkFd  float64
)

func BenchmarkMat4Mul(b *testing.B) {
	m, n := rnd4(rand.New(rand.NewPCG(1, 1))), Mat4Identity().Scale(0.5)
	for b.Loop() {
		m = m.Mul(n).Add(n)
	}
	sinkM4 = m
}

func BenchmarkMat4MulVec(b *testing.B) {
	m, v := rnd4(rand.New(rand.NewPCG(1, 1))).Scale(0.25), Vec4{1, 2, 3, 4}
	for b.Loop() {
		v = m.MulVec(v)
	}
	sinkV4 = v
}

// BenchmarkMat4MulVecs transforms a slice of points, the common loop in
// graphics code.
func BenchmarkMat4MulVecs(b *testing.B) {
	m := rnd4(rand.New(rand.NewPCG(1, 1)))
	pts := make([]Vec4, 1024)
	for i := range pts {
		pts[i] = Vec4{float32(i), 1, 2, 1}
	}
	out := make([]Vec4, len(pts))
	for b.Loop() {
		for i, p := range pts {
			out[i] = m.MulVec(p)
		}
	}
	sinkV4 = out[7]
}

func BenchmarkVec4Dot(b *testing.B) {
	v, w := Vec4{1, 2, 3, 4}, Vec4{0.5, 0.25, 0.125, 0.0625}
	var s float32
	for b.Loop() {
		s += v.Dot(w)
		v[0] = s
	}
	sinkF = s
}

func BenchmarkVec3Cross(b *testing.B) {
	v, w := Vec3{1, 2, 3}, Vec3{0.5, 0.25, 0.125}
	for b.Loop() {
		v = v.Cross(w).Normalize()
	}
	sinkV3 = v
}

func BenchmarkMat4Inverse(b *testing.B) {
	m := rnd4(rand.New(rand.NewPCG(1, 1))).Add(Mat4Identity().Scale(4))
	for b.Loop() {
		m, _ = m.Inverse()
	}
	sinkM4 = m
}

func BenchmarkMat4dMul(b *testing.B) {
	m, n := Mat4dIdentity(), Mat4dIdentity().Scale(0.5)
	m[0][1] = 0.25
	for b.Loop() {
		m = m.Mul(n).Add(n)
	}
	sinkM4d = m
}

func BenchmarkMat4dMulVec(b *testing.B) {
	m, v := Mat4dIdentity().Scale(0.5), Vec4d{1, 2, 3, 4}
	m[1][0] = 0.125
	for b.Loop() {
		v = m.MulVec(v)
	}
	sinkV4d = v
}
