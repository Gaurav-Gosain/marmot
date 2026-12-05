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
// Every method has a plain Go body that any Go compiler builds. marmot
// compiles the hot methods (Mul, MulVec, Dot, Cross) to vector code.
//
// Operations follow the Go rules for float32 and float64 arithmetic: no
// fused multiply-add is assumed, so results match across compilers within
// the rounding that Go allows.
package vec

//go:generate go test -run TestGenerated -update
