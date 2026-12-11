package vec_test

import (
	"fmt"
	"math"

	"github.com/Gaurav-Gosain/marmot/vec"
)

// In a .go file, the methods do what the operators of a .mgo file do.
func Example_methods() {
	a := vec.Vec3{1, 2, 3}
	b := vec.Vec3{4, 5, 6}
	fmt.Println(a.Add(b))
	fmt.Println(b.Sub(a))
	fmt.Println(a.Scale(2))
	fmt.Println(a.Mul(b))
	fmt.Println(a.Dot(b))
	fmt.Println(a.Cross(b))
	// Output:
	// [5 7 9]
	// [3 3 3]
	// [2 4 6]
	// [4 10 18]
	// 32
	// [-3 6 -3]
}

// The vectors are arrays: index them, compare them with ==, and copy them
// by assignment.
func Example_arrays() {
	v := vec.Vec4{1, 2, 3, 4}
	w := v
	w[3] = 0
	fmt.Println(v[0], v[3], w[3])
	fmt.Println(v == w, v.Vec3() == w.Vec3())
	// Output:
	// 1 4 0
	// false true
}

func ExampleVec3_Normalize() {
	v := vec.Vec3{3, 0, 4}
	fmt.Println(v.Len())
	fmt.Println(v.Normalize())
	// Output:
	// 5
	// [0.6 0 0.8]
}

func ExampleVec3_Lerp() {
	a := vec.Vec3{0, 0, 0}
	b := vec.Vec3{10, 20, 40}
	fmt.Println(a.Lerp(b, 0.25))
	// Output: [2.5 5 10]
}

// A model matrix that scales by 2 and then moves by (1, 2, 3). A point has
// w = 1 and moves. A direction has w = 0 and only scales.
func ExampleMat4_MulVec() {
	model := vec.Mat4Translate(vec.Vec3{1, 2, 3}).Mul(vec.Mat4Scale(vec.Vec3{2, 2, 2}))
	fmt.Println(model.MulVec(vec.Vec4{1, 1, 1, 1}))
	fmt.Println(model.MulVec(vec.Vec4{1, 0, 0, 0}))
	// Output:
	// [3 4 5 1]
	// [2 0 0 0]
}

// Matrices are column-major: m[c] is column c, and At takes the row first.
func ExampleMat4_At() {
	m := vec.Mat4Translate(vec.Vec3{7, 8, 9})
	fmt.Println(m[3])
	fmt.Println(m.At(0, 3), m.Row(0))
	// Output:
	// [7 8 9 1]
	// 7 [1 0 0 7]
}

func ExampleMat4_Inverse() {
	m := vec.Mat4Translate(vec.Vec3{1, 2, 3}).Mul(vec.Mat4Scale(vec.Vec3{2, 2, 2}))
	inv, ok := m.Inverse()
	fmt.Println(ok, m.Det())
	fmt.Println(inv.MulVec(vec.Vec4{3, 4, 5, 1}))
	_, ok = vec.Mat4Scale(vec.Vec3{1, 0, 1}).Inverse()
	fmt.Println(ok)
	// Output:
	// true 8
	// [1 1 1 1]
	// false
}

// A camera: the view matrix moves the world so that the eye is at the
// origin, and the projection maps the visible depth to [0, 1]. Here the eye
// looks at the origin from 5 units away, so the origin gets depth 0.8889
// between the near plane at 1 and the far plane at 10.
func ExampleMat4Perspective() {
	view := vec.Mat4LookAt(vec.Vec3{0, 0, 5}, vec.Vec3{0, 0, 0}, vec.Vec3{0, 1, 0})
	proj := vec.Mat4Perspective(math.Pi/2, 16.0/9, 1, 10)
	clip := proj.Mul(view).MulVec(vec.Vec4{0, 0, 0, 1})
	fmt.Printf("w %.1f depth %.4f\n", clip[3], clip[2]/clip[3])
	// Output: w 5.0 depth 0.8889
}

// The float64 forms have a d suffix.
func ExampleVec3d() {
	v := vec.Vec3d{1, 2, 2}
	fmt.Println(v.Len(), v.Scale(0.5))
	// Output: 3 [0.5 1 1]
}
