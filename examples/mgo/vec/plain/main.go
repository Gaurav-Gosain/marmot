// The Go form of ../main.mgo: each operator, swizzle and product is
// written the way marmot gen lowers it. Both programs print out.golden.
package main

import (
	"fmt"
	"math"

	"github.com/Gaurav-Gosain/marmot/vec"
)

func main() {
	a := vec.Vec4{1, 2, 3, 4}
	b := vec.Vec4{0.5, 1, 1.5, 2}

	fmt.Println("a + b     ", vec.Vec4{a[0] + b[0], a[1] + b[1], a[2] + b[2], a[3] + b[3]})
	fmt.Println("a - b     ", vec.Vec4{a[0] - b[0], a[1] - b[1], a[2] - b[2], a[3] - b[3]})
	fmt.Println("a * b     ", vec.Vec4{a[0] * b[0], a[1] * b[1], a[2] * b[2], a[3] * b[3]})
	fmt.Println("a / b     ", vec.Vec4{a[0] / b[0], a[1] / b[1], a[2] / b[2], a[3] / b[3]})
	fmt.Println("a*2 + 1   ", vec.Vec4{a[0]*2 + 1, a[1]*2 + 1, a[2]*2 + 1, a[3]*2 + 1})
	fmt.Println("-a        ", vec.Vec4{-a[0], -a[1], -a[2], -a[3]})

	// A swizzle reads elements by index and has the vec type of its
	// length. A swizzle write is a tuple assignment.
	fmt.Println("a.xyz     ", vec.Vec3{a[0], a[1], a[2]})
	fmt.Println("a.wzyx    ", vec.Vec4{a[3], a[2], a[1], a[0]})
	n := vec.Vec3{7, 8, 9}
	a[2], a[1], a[0] = n[0], n[1], n[2]
	fmt.Println("a.zyx = n ", a)

	// The matrix product is Mul, and a matrix times a vector is MulVec.
	z := vec.Vec3{0, 0, 1}
	model := vec.Mat4Translate(vec.Vec3{10, 0, 0}).Mul(vec.Mat4Rotate(math.Pi/2, z)).Mul(vec.Mat4Scale(vec.Vec3{2, 2, 2}))
	fmt.Println("model * p ", round(model.MulVec(vec.Vec4{1, 0, 0, 1})))

	step := vec.Mat4Rotate(math.Pi/4, z)
	p := vec.Vec4{1, 0, 0, 1}
	for i := range 8 {
		p = step.MulVec(p)
		r := round(p)
		fmt.Println("turn", i+1, [2]float32{r[0], r[1]})
	}
}

// round rounds each element to two decimals, so the output does not
// depend on the last bits of sin and cos.
func round(v vec.Vec4) vec.Vec4 {
	for i, x := range v {
		r := float32(math.Round(float64(x)*100) / 100)
		if r == 0 {
			r = 0 // no negative zero
		}
		v[i] = r
	}
	return v
}
