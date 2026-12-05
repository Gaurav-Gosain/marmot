package vec

import "math"

// Vec2 is a vector of two float32 values: x and y.
type Vec2 [2]float32

// Vec3 is a vector of three float32 values: x, y and z.
type Vec3 [3]float32

// Vec4 is a vector of four float32 values: x, y, z and w.
type Vec4 [4]float32

// Mat2 is a 2x2 float32 matrix in column-major order: m[c][r].
type Mat2 [2]Vec2

// Mat3 is a 3x3 float32 matrix in column-major order: m[c][r].
type Mat3 [3]Vec3

// Mat4 is a 4x4 float32 matrix in column-major order: m[c][r].
type Mat4 [4]Vec4

// Vec2 methods.

func (v Vec2) Add(w Vec2) Vec2             { return Vec2{v[0] + w[0], v[1] + w[1]} }
func (v Vec2) Sub(w Vec2) Vec2             { return Vec2{v[0] - w[0], v[1] - w[1]} }
func (v Vec2) Mul(w Vec2) Vec2             { return Vec2{v[0] * w[0], v[1] * w[1]} }
func (v Vec2) Scale(s float32) Vec2        { return Vec2{v[0] * s, v[1] * s} }
func (v Vec2) Neg() Vec2                   { return Vec2{-v[0], -v[1]} }
func (v Vec2) Dot(w Vec2) float32          { return v[0]*w[0] + v[1]*w[1] }
func (v Vec2) LenSq() float32              { return v.Dot(v) }
func (v Vec2) Len() float32                { return float32(math.Sqrt(float64(v.LenSq()))) }
func (v Vec2) Normalize() Vec2             { return v.Scale(1 / v.Len()) }
func (v Vec2) Lerp(w Vec2, t float32) Vec2 { return v.Add(w.Sub(v).Scale(t)) }

// Cross is the z component of the cross product of v and w as 3D vectors.
func (v Vec2) Cross(w Vec2) float32 { return v[0]*w[1] - v[1]*w[0] }

// Vec3 methods.

func (v Vec3) Add(w Vec3) Vec3             { return Vec3{v[0] + w[0], v[1] + w[1], v[2] + w[2]} }
func (v Vec3) Sub(w Vec3) Vec3             { return Vec3{v[0] - w[0], v[1] - w[1], v[2] - w[2]} }
func (v Vec3) Mul(w Vec3) Vec3             { return Vec3{v[0] * w[0], v[1] * w[1], v[2] * w[2]} }
func (v Vec3) Scale(s float32) Vec3        { return Vec3{v[0] * s, v[1] * s, v[2] * s} }
func (v Vec3) Neg() Vec3                   { return Vec3{-v[0], -v[1], -v[2]} }
func (v Vec3) Dot(w Vec3) float32          { return v[0]*w[0] + v[1]*w[1] + v[2]*w[2] }
func (v Vec3) LenSq() float32              { return v.Dot(v) }
func (v Vec3) Len() float32                { return float32(math.Sqrt(float64(v.LenSq()))) }
func (v Vec3) Normalize() Vec3             { return v.Scale(1 / v.Len()) }
func (v Vec3) Lerp(w Vec3, t float32) Vec3 { return v.Add(w.Sub(v).Scale(t)) }

// Cross is the cross product v x w.
func (v Vec3) Cross(w Vec3) Vec3 {
	return Vec3{
		v[1]*w[2] - v[2]*w[1],
		v[2]*w[0] - v[0]*w[2],
		v[0]*w[1] - v[1]*w[0],
	}
}

// Vec4 returns v extended with w.
func (v Vec3) Vec4(w float32) Vec4 { return Vec4{v[0], v[1], v[2], w} }

// Vec4 methods.

func (v Vec4) Add(w Vec4) Vec4 { return Vec4{v[0] + w[0], v[1] + w[1], v[2] + w[2], v[3] + w[3]} }
func (v Vec4) Sub(w Vec4) Vec4 { return Vec4{v[0] - w[0], v[1] - w[1], v[2] - w[2], v[3] - w[3]} }
func (v Vec4) Mul(w Vec4) Vec4 { return Vec4{v[0] * w[0], v[1] * w[1], v[2] * w[2], v[3] * w[3]} }
func (v Vec4) Scale(s float32) Vec4 {
	return Vec4{v[0] * s, v[1] * s, v[2] * s, v[3] * s}
}
func (v Vec4) Neg() Vec4 { return Vec4{-v[0], -v[1], -v[2], -v[3]} }

// Dot is the dot product of v and w, summed as (v0w0 + v1w1) + (v2w2 + v3w3).
func (v Vec4) Dot(w Vec4) float32 {
	return (v[0]*w[0] + v[1]*w[1]) + (v[2]*w[2] + v[3]*w[3])
}
func (v Vec4) LenSq() float32              { return v.Dot(v) }
func (v Vec4) Len() float32                { return float32(math.Sqrt(float64(v.LenSq()))) }
func (v Vec4) Normalize() Vec4             { return v.Scale(1 / v.Len()) }
func (v Vec4) Lerp(w Vec4, t float32) Vec4 { return v.Add(w.Sub(v).Scale(t)) }

// Vec3 returns the x, y and z components of v.
func (v Vec4) Vec3() Vec3 { return Vec3{v[0], v[1], v[2]} }

// Mat2 methods.

// Mat2Identity returns the 2x2 identity matrix.
func Mat2Identity() Mat2 { return Mat2{{1, 0}, {0, 1}} }

// At returns the element in row r and column c.
func (m Mat2) At(r, c int) float32 { return m[c][r] }

// Row returns row r of m.
func (m Mat2) Row(r int) Vec2 { return Vec2{m[0][r], m[1][r]} }

// MulVec returns the matrix product m v, with v as a column.
func (m Mat2) MulVec(v Vec2) Vec2 { return m[0].Scale(v[0]).Add(m[1].Scale(v[1])) }

// Mul returns the matrix product m n.
func (m Mat2) Mul(n Mat2) Mat2 { return Mat2{m.MulVec(n[0]), m.MulVec(n[1])} }

func (m Mat2) Add(n Mat2) Mat2      { return Mat2{m[0].Add(n[0]), m[1].Add(n[1])} }
func (m Mat2) Sub(n Mat2) Mat2      { return Mat2{m[0].Sub(n[0]), m[1].Sub(n[1])} }
func (m Mat2) Scale(s float32) Mat2 { return Mat2{m[0].Scale(s), m[1].Scale(s)} }

// Hadamard returns the element-wise product of m and n.
func (m Mat2) Hadamard(n Mat2) Mat2 { return Mat2{m[0].Mul(n[0]), m[1].Mul(n[1])} }

func (m Mat2) Transpose() Mat2 { return Mat2{m.Row(0), m.Row(1)} }
func (m Mat2) Det() float32    { return m[0][0]*m[1][1] - m[1][0]*m[0][1] }

// Inverse returns the inverse of m, and false when m is singular.
func (m Mat2) Inverse() (Mat2, bool) {
	d := m.Det()
	if d == 0 {
		return Mat2{}, false
	}
	s := 1 / d
	return Mat2{{m[1][1] * s, -m[0][1] * s}, {-m[1][0] * s, m[0][0] * s}}, true
}

// Mat3 methods.

// Mat3Identity returns the 3x3 identity matrix.
func Mat3Identity() Mat3 { return Mat3{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}} }

// At returns the element in row r and column c.
func (m Mat3) At(r, c int) float32 { return m[c][r] }

// Row returns row r of m.
func (m Mat3) Row(r int) Vec3 { return Vec3{m[0][r], m[1][r], m[2][r]} }

// MulVec returns the matrix product m v, with v as a column.
func (m Mat3) MulVec(v Vec3) Vec3 {
	return m[0].Scale(v[0]).Add(m[1].Scale(v[1])).Add(m[2].Scale(v[2]))
}

// Mul returns the matrix product m n.
func (m Mat3) Mul(n Mat3) Mat3 { return Mat3{m.MulVec(n[0]), m.MulVec(n[1]), m.MulVec(n[2])} }

func (m Mat3) Add(n Mat3) Mat3 { return Mat3{m[0].Add(n[0]), m[1].Add(n[1]), m[2].Add(n[2])} }
func (m Mat3) Sub(n Mat3) Mat3 { return Mat3{m[0].Sub(n[0]), m[1].Sub(n[1]), m[2].Sub(n[2])} }
func (m Mat3) Scale(s float32) Mat3 {
	return Mat3{m[0].Scale(s), m[1].Scale(s), m[2].Scale(s)}
}

// Hadamard returns the element-wise product of m and n.
func (m Mat3) Hadamard(n Mat3) Mat3 {
	return Mat3{m[0].Mul(n[0]), m[1].Mul(n[1]), m[2].Mul(n[2])}
}

func (m Mat3) Transpose() Mat3 { return Mat3{m.Row(0), m.Row(1), m.Row(2)} }

// Det returns the determinant of m.
func (m Mat3) Det() float32 { return m[0].Dot(m[1].Cross(m[2])) }

// Inverse returns the inverse of m, and false when m is singular.
func (m Mat3) Inverse() (Mat3, bool) {
	// The rows of the inverse are the cross products of the columns,
	// divided by the determinant.
	r0, r1, r2 := m[1].Cross(m[2]), m[2].Cross(m[0]), m[0].Cross(m[1])
	d := m[0].Dot(r0)
	if d == 0 {
		return Mat3{}, false
	}
	return Mat3{r0, r1, r2}.Transpose().Scale(1 / d), true
}

// Mat4 methods.

// Mat4Identity returns the 4x4 identity matrix.
func Mat4Identity() Mat4 {
	return Mat4{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 0, 1}}
}

// At returns the element in row r and column c.
func (m Mat4) At(r, c int) float32 { return m[c][r] }

// Row returns row r of m.
func (m Mat4) Row(r int) Vec4 { return Vec4{m[0][r], m[1][r], m[2][r], m[3][r]} }

// MulVec returns the matrix product m v, with v as a column. It sums the
// columns of m scaled by the elements of v, as (c0 + c1) + (c2 + c3).
func (m Mat4) MulVec(v Vec4) Vec4 {
	return m[0].Scale(v[0]).Add(m[1].Scale(v[1])).Add(m[2].Scale(v[2]).Add(m[3].Scale(v[3])))
}

// Mul returns the matrix product m n. Each column is m.MulVec(n[c]), with
// the same sum order. The element loops vectorize four lanes wide in marmot,
// where four MulVec calls in a composite literal give two.
func (m Mat4) Mul(n Mat4) Mat4 {
	var r Mat4
	for c := range 4 {
		v := n[c]
		for i := range 4 {
			r[c][i] = (m[0][i]*v[0] + m[1][i]*v[1]) + (m[2][i]*v[2] + m[3][i]*v[3])
		}
	}
	return r
}

func (m Mat4) Add(n Mat4) Mat4 {
	return Mat4{m[0].Add(n[0]), m[1].Add(n[1]), m[2].Add(n[2]), m[3].Add(n[3])}
}
func (m Mat4) Sub(n Mat4) Mat4 {
	return Mat4{m[0].Sub(n[0]), m[1].Sub(n[1]), m[2].Sub(n[2]), m[3].Sub(n[3])}
}
func (m Mat4) Scale(s float32) Mat4 {
	return Mat4{m[0].Scale(s), m[1].Scale(s), m[2].Scale(s), m[3].Scale(s)}
}

// Hadamard returns the element-wise product of m and n.
func (m Mat4) Hadamard(n Mat4) Mat4 {
	return Mat4{m[0].Mul(n[0]), m[1].Mul(n[1]), m[2].Mul(n[2]), m[3].Mul(n[3])}
}

func (m Mat4) Transpose() Mat4 { return Mat4{m.Row(0), m.Row(1), m.Row(2), m.Row(3)} }

// Det returns the determinant of m.
func (m Mat4) Det() float32 {
	a, b, c, d := m[0], m[1], m[2], m[3]
	s0 := a[0]*b[1] - b[0]*a[1]
	s1 := a[0]*b[2] - b[0]*a[2]
	s2 := a[0]*b[3] - b[0]*a[3]
	s3 := a[1]*b[2] - b[1]*a[2]
	s4 := a[1]*b[3] - b[1]*a[3]
	s5 := a[2]*b[3] - b[2]*a[3]
	c5 := c[2]*d[3] - d[2]*c[3]
	c4 := c[1]*d[3] - d[1]*c[3]
	c3 := c[1]*d[2] - d[1]*c[2]
	c2 := c[0]*d[3] - d[0]*c[3]
	c1 := c[0]*d[2] - d[0]*c[2]
	c0 := c[0]*d[1] - d[0]*c[1]
	return s0*c5 - s1*c4 + s2*c3 + s3*c2 - s4*c1 + s5*c0
}

// Inverse returns the inverse of m, and false when m is singular. It uses
// the 2x2 sub-determinants of the first two and the last two columns.
func (m Mat4) Inverse() (Mat4, bool) {
	a, b, c, d := m[0], m[1], m[2], m[3]
	s0 := a[0]*b[1] - b[0]*a[1]
	s1 := a[0]*b[2] - b[0]*a[2]
	s2 := a[0]*b[3] - b[0]*a[3]
	s3 := a[1]*b[2] - b[1]*a[2]
	s4 := a[1]*b[3] - b[1]*a[3]
	s5 := a[2]*b[3] - b[2]*a[3]
	c5 := c[2]*d[3] - d[2]*c[3]
	c4 := c[1]*d[3] - d[1]*c[3]
	c3 := c[1]*d[2] - d[1]*c[2]
	c2 := c[0]*d[3] - d[0]*c[3]
	c1 := c[0]*d[2] - d[0]*c[2]
	c0 := c[0]*d[1] - d[0]*c[1]
	det := s0*c5 - s1*c4 + s2*c3 + s3*c2 - s4*c1 + s5*c0
	if det == 0 {
		return Mat4{}, false
	}
	k := 1 / det
	var r Mat4
	r[0][0] = (b[1]*c5 - b[2]*c4 + b[3]*c3) * k
	r[0][1] = (-a[1]*c5 + a[2]*c4 - a[3]*c3) * k
	r[0][2] = (d[1]*s5 - d[2]*s4 + d[3]*s3) * k
	r[0][3] = (-c[1]*s5 + c[2]*s4 - c[3]*s3) * k
	r[1][0] = (-b[0]*c5 + b[2]*c2 - b[3]*c1) * k
	r[1][1] = (a[0]*c5 - a[2]*c2 + a[3]*c1) * k
	r[1][2] = (-d[0]*s5 + d[2]*s2 - d[3]*s1) * k
	r[1][3] = (c[0]*s5 - c[2]*s2 + c[3]*s1) * k
	r[2][0] = (b[0]*c4 - b[1]*c2 + b[3]*c0) * k
	r[2][1] = (-a[0]*c4 + a[1]*c2 - a[3]*c0) * k
	r[2][2] = (d[0]*s4 - d[1]*s2 + d[3]*s0) * k
	r[2][3] = (-c[0]*s4 + c[1]*s2 - c[3]*s0) * k
	r[3][0] = (-b[0]*c3 + b[1]*c1 - b[2]*c0) * k
	r[3][1] = (a[0]*c3 - a[1]*c1 + a[2]*c0) * k
	r[3][2] = (-d[0]*s3 + d[1]*s1 - d[2]*s0) * k
	r[3][3] = (c[0]*s3 - c[1]*s1 + c[2]*s0) * k
	return r, true
}

// Mat4Translate returns the matrix that moves points by t.
func Mat4Translate(t Vec3) Mat4 {
	m := Mat4Identity()
	m[3] = t.Vec4(1)
	return m
}

// Mat4Scale returns the matrix that scales each axis by s.
func Mat4Scale(s Vec3) Mat4 {
	return Mat4{{s[0], 0, 0, 0}, {0, s[1], 0, 0}, {0, 0, s[2], 0}, {0, 0, 0, 1}}
}

// Mat4Rotate returns the matrix that rotates by angle radians about axis,
// counter-clockwise when the axis points to the viewer. axis must not be zero.
func Mat4Rotate(angle float32, axis Vec3) Mat4 {
	a := axis.Normalize()
	s, c := math.Sincos(float64(angle))
	sn, cs := float32(s), float32(c)
	t := 1 - cs
	x, y, z := a[0], a[1], a[2]
	return Mat4{
		{t*x*x + cs, t*x*y + sn*z, t*x*z - sn*y, 0},
		{t*x*y - sn*z, t*y*y + cs, t*y*z + sn*x, 0},
		{t*x*z + sn*y, t*y*z - sn*x, t*z*z + cs, 0},
		{0, 0, 0, 1},
	}
}

// Mat4Perspective returns a right-handed perspective projection with a
// vertical field of view of fovy radians, mapping depth to [0, 1] as WebGPU,
// Vulkan, Metal and Direct3D do.
func Mat4Perspective(fovy, aspect, near, far float32) Mat4 {
	f := float32(1 / math.Tan(float64(fovy)/2))
	r := 1 / (near - far)
	return Mat4{
		{f / aspect, 0, 0, 0},
		{0, f, 0, 0},
		{0, 0, far * r, -1},
		{0, 0, near * far * r, 0},
	}
}

// Mat4Ortho returns a right-handed orthographic projection mapping depth to
// [0, 1].
func Mat4Ortho(left, right, bottom, top, near, far float32) Mat4 {
	rl, tb, fn := 1/(right-left), 1/(top-bottom), 1/(near-far)
	return Mat4{
		{2 * rl, 0, 0, 0},
		{0, 2 * tb, 0, 0},
		{0, 0, fn, 0},
		{-(right + left) * rl, -(top + bottom) * tb, near * fn, 1},
	}
}

// Mat4LookAt returns a right-handed view matrix for an eye at eye looking at
// center, with up as the up direction.
func Mat4LookAt(eye, center, up Vec3) Mat4 {
	f := center.Sub(eye).Normalize()
	s := f.Cross(up).Normalize()
	u := s.Cross(f)
	return Mat4{
		{s[0], u[0], -f[0], 0},
		{s[1], u[1], -f[1], 0},
		{s[2], u[2], -f[2], 0},
		{-s.Dot(eye), -u.Dot(eye), f.Dot(eye), 1},
	}
}
