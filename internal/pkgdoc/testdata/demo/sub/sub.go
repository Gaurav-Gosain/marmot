// Package sub uses package demo.
package sub

import "example.com/demo"

// Unit is the unit that sub uses.
const Unit = demo.Metre

// Total returns the sum of the areas.
func Total(shapes ...demo.Shape) float64 {
	t := 0.0
	for _, s := range shapes {
		t += demo.Area(s)
	}
	return t
}
