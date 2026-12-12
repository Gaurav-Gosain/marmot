// Package vec holds small vectors and matrices for graphics and geometry:
// Vec2, Vec3 and Vec4, and the square matrices Mat2, Mat3 and Mat4, in
// float32, with float64 forms named with a d suffix (Vec4d, Mat4d).
//
// The types are Go arrays, so they are values: assignment copies them, ==
// compares every element, and a Mat4 has the memory layout of 16 float32
// values. Matrices are column-major, as in WGSL, GLSL and Odin: m[c] is
// column c and m[c][r] is the element in row r. A Mat4 can go into a GPU
// uniform buffer as it is.
//
// In a .mgo file, the arithmetic operators work element by element on
// these types, a scalar applies to every element, the selectors x, y, z
// and w (or r, g, b and a) name elements, and * between matrices is the
// matrix product. A swizzle of several elements has the type of its
// length: p.xyz on a Vec4 is a Vec3, so the methods apply to it:
//
//	p := proj * view * model * vec.Vec4{x, y, z, 1}
//	c := (a + b) * 0.5
//	n := p.xyz
//	v.zyx = w
//
// marmot gen lowers this to plain Go:
//
//	p := proj.Mul(view).Mul(model).MulVec(vec.Vec4{x, y, z, 1})
//	c := vec.Vec4{(a[0] + b[0]) * 0.5, (a[1] + b[1]) * 0.5, ...}
//	n := vec.Vec3{p[0], p[1], p[2]}
//	v[2], v[1], v[0] = w[0], w[1], w[2]
//
// In Go, call the methods: Add, Sub, Scale, Mul, MulVec.
//
// # Differences from Go
//
// The package is plain Go. gc builds it, and every method has a plain Go
// body. Two things need marmot:
//
//   - The operators on vectors and matrices are .mgo syntax. gc does not
//     read .mgo files. Run marmot gen to write the plain Go, or build with
//     marmot and MARMOT_MGO=1.
//   - marmot compiles the hot methods (Mul, MulVec, Dot, Cross) to vector
//     instructions. gc compiles them to scalar code.
//
// Operations follow the Go rules for float32 and float64 arithmetic: no
// fused multiply-add is assumed, so results match across compilers within
// the rounding that Go allows.
package vec

//go:generate go test -run TestGenerated -update
