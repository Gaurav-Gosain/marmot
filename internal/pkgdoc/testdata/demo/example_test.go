package demo_test

import (
	"fmt"

	"example.com/demo"
)

func Example() {
	s := demo.NewSquare(3)
	fmt.Println(s.Area())
	// Output: 9
}

func ExampleSquare_Scale() {
	// Doubling the side gives four times the area.
	s := demo.NewSquare(1).Scale(2)
	fmt.Println(demo.Area(s))
	// Output:
	// 4
}

func ExampleUnit_String_short() {
	fmt.Println(demo.Metre, demo.Millimetre)
	// Output: m mm
}
