// Package demo is a small package for the documentation tests.
//
// # Shapes
//
// A [Shape] has an [Area]. [NewSquare] makes a [Square], and [Square.Scale]
// grows it. See also [fmt.Stringer] and [example.com/demo/sub].
//
//	s := demo.NewSquare(2)
//	fmt.Println(s.Area())
package demo

import (
	"fmt"
	"io"
)

// Units of length.
const (
	Millimetre Unit = iota // one thousandth of a metre
	Metre                  // the SI unit
	unexported
)

// MaxSide is the largest side a [Square] may have.
const MaxSide = 1 << 20

// ErrTooBig is returned when a side passes [MaxSide].
var ErrTooBig = fmt.Errorf("demo: side too big")

// Unit is a unit of length.
type Unit int

// String returns the unit's name.
func (u Unit) String() string {
	if u == Metre {
		return "m"
	}
	return "mm"
}

// Shape is anything with an area.
type Shape interface {
	Area() float64
}

// Square is a square with sides of length Side.
type Square struct {
	Side float64 // in Unit
	Unit Unit
	note string
}

// NewSquare returns a square with the given side, in metres.
func NewSquare(side float64) *Square {
	return &Square{Side: side, Unit: Metre}
}

// Area returns the side squared.
func (s *Square) Area() float64 { return s.Side * s.Side }

// Scale multiplies the side by k and returns s.
func (s *Square) Scale(k float64) *Square {
	s.Side *= k
	return s
}

// WriteTo writes a description of s to w.
func (s *Square) WriteTo(w io.Writer) (int64, error) {
	n, err := fmt.Fprintf(w, "square %g%v", s.Side, s.Unit)
	return int64(n), err
}

// Area returns the area of sh, or 0 for nil. It calls [Shape.Area], which
// for a [Square] reads [Square.Side].
func Area(sh Shape) float64 {
	if sh == nil {
		return 0
	}
	return sh.Area()
}

// Pair holds two values of any type.
type Pair[K comparable, V any] struct {
	Key   K
	Value V
}

// Swap returns the pair with key and value swapped.
func Swap[K, V comparable](p Pair[K, V]) Pair[V, K] {
	return Pair[V, K]{Key: p.Value, Value: p.Key}
}

// Old is the old name of [Area].
//
// Deprecated: use [Area].
func Old(sh Shape) float64 { return Area(sh) }
