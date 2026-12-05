// mat4: 4x4 float32 matrix products on values, in the forms of the vec
// package (Mat4.Mul element loops and Mat4.MulVec), as a graphics or
// physics loop runs them. The matrices hold small integers and a signed
// permutation, so every product is exact and the checksum does not depend
// on rounding or fused multiply-adds.
package main

const reps = 60000000

type Vec4 [4]float32
type Mat4 [4]Vec4

func (v Vec4) Scale(s float32) Vec4 { return Vec4{v[0] * s, v[1] * s, v[2] * s, v[3] * s} }
func (v Vec4) Add(w Vec4) Vec4      { return Vec4{v[0] + w[0], v[1] + w[1], v[2] + w[2], v[3] + w[3]} }

// MulVec returns m v.
//
//go:noinline
func (m Mat4) MulVec(v Vec4) Vec4 {
	return m[0].Scale(v[0]).Add(m[1].Scale(v[1])).Add(m[2].Scale(v[2]).Add(m[3].Scale(v[3])))
}

// Mul returns the matrix product m n, column by column in element loops.
//
//go:noinline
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

func main() {
	// m is a signed permutation: each product moves and negates entries.
	m := Mat4{{0, 1, 0, 0}, {0, 0, -1, 0}, {1, 0, 0, 0}, {0, 0, 0, -1}}
	var p Mat4
	for c := range 4 {
		for i := range 4 {
			p[c][i] = float32(c*4 + i - 7)
		}
	}
	v := Vec4{1, -2, 3, -4}
	for r := 0; r < reps; r++ {
		p = m.Mul(p)
		d := float32(1 - 2*(r&1))
		p[r&3][(r>>2)&3] += d
		if r&7 == 0 {
			v = m.MulVec(v)
			v[(r>>3)&3] -= d
		}
	}
	var sum, w int64
	for c := range 4 {
		for i := range 4 {
			w++
			sum += w * int64(p[c][i])
		}
		sum += 100 * int64(c+1) * int64(v[c])
	}
	println("mat4", sum)
}
