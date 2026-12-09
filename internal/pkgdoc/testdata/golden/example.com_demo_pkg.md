# package demo

    import "example.com/demo"

Module example.com/demo. HTML page: index.html.

## Example (sizes)

In .mgo, the marmot superset of Go:

```mgo
package demo_test

import (
	"fmt"

	"example.com/demo"
)

// Size is an enum: it lowers to integer constants with a String method.
enum Size { Small, Large }

// The side of a square for each size, picked with match.
func Example_sizes() {
	for _, s := range []Size{Small, Large} {
		var side float64
		match s {
		case Small:
			side = 1
		case Large:
			side = 3
		}
		fmt.Println(s, demo.Area(demo.NewSquare(side)))
	}
	// Output:
	// Small 1
	// Large 9
}
```

The Go it lowers to:

```go
package demo_test

import (
	"fmt"

	"example.com/demo"
)

// Size is an enum: it lowers to integer constants with a String method.
type Size int

const (
	Small Size = iota
	Large
)

func (x Size) String() string {
	switch x {
	case Small:
		return "Small"
	case Large:
		return "Large"
	}
	var b [20]byte
	i := len(b)
	n := int64(x)
	u := uint64(n)
	if n < 0 {
		u = -u
	}
	for {
		i--
		b[i] = byte('0' + u%10)
		u /= 10
		if u == 0 {
			break
		}
	}
	if n < 0 {
		i--
		b[i] = '-'
	}
	return "Size(" + string(b[i:]) + ")"
}

// The side of a square for each size, picked with match.
func Example_sizes() {
	for _, s := range []Size{Small, Large} {
		var side float64
		switch s {
		case Small:
			side = 1
		case Large:
			side = 3
		default:
			panic("mgo: match on a Size value that is not a variant at example_test.mgo:16")
		}
		fmt.Println(s, demo.Area(demo.NewSquare(side)))
	}
	// Output:
	// Small 1
	// Large 9
}
```

Output:

```
Small 1
Large 9
```

Package demo is a small package for the documentation tests.

## Shapes {#hdr-Shapes}

A [Shape](#Shape) has an [Area](#Area). [NewSquare](#NewSquare) makes a [Square](#Square), and [Square.Scale](#Square.Scale) grows it. See also [fmt.Stringer](https://pkg.go.dev/fmt#Stringer) and [example.com/demo/sub](../../example.com/demo/sub/pkg.md).

	s := demo.NewSquare(2)
	fmt.Println(s.Area())

### Example

```go
s := demo.NewSquare(3)
fmt.Println(s.Area())
```

Output:

```
9
```

## Constants

```go
const MaxSide = 1 << 20
```

MaxSide is the largest side a [Square](#Square) may have.

## Variables

```go
var ErrTooBig = fmt.Errorf("demo: side too big")
```

ErrTooBig is returned when a side passes [MaxSide](#MaxSide).

## Functions

### func Area

```go
func Area(sh Shape) float64
```

Area returns the area of sh, or 0 for nil. It calls [Shape.Area](#Shape.Area), which for a [Square](#Square) reads [Square.Side](#Square.Side).

Used by example.com/demo/sub.

### func Old

```go
func Old(sh Shape) float64
```

Old is the old name of [Area](#Area).

Deprecated: use [Area](#Area).

## Types

### type Pair

```go
type Pair[K comparable, V any] struct {
	Key   K
	Value V
}
```

Pair holds two values of any type.

#### func Swap

```go
func Swap[K, V comparable](p Pair[K, V]) Pair[V, K]
```

Swap returns the pair with key and value swapped.

### type Shape

```go
type Shape interface {
	Area() float64
}
```

Shape is anything with an area.

Used by example.com/demo/sub.

### type Square

```go
type Square struct {
	Side float64 // in Unit
	Unit Unit
	// contains filtered or unexported fields
}
```

Square is a square with sides of length Side.

#### func NewSquare

```go
func NewSquare(side float64) *Square
```

NewSquare returns a square with the given side, in metres.

#### func (*Square) Area

```go
func (s *Square) Area() float64
```

Area returns the side squared.

#### func (*Square) Scale

```go
func (s *Square) Scale(k float64) *Square
```

Scale multiplies the side by k and returns s.

##### Example

```go
// Doubling the side gives four times the area.
s := demo.NewSquare(1).Scale(2)
fmt.Println(demo.Area(s))
```

Output:

```
4
```

#### func (*Square) WriteTo

```go
func (s *Square) WriteTo(w io.Writer) (int64, error)
```

WriteTo writes a description of s to w.

### type Unit

```go
type Unit int
```

Unit is a unit of length.

```go
const (
	Millimetre Unit = iota // one thousandth of a metre
	Metre                  // the SI unit
)
```

Units of length.

Used by example.com/demo/sub.

#### func (Unit) String

```go
func (u Unit) String() string
```

String returns the unit's name.

##### Example (short)

```go
fmt.Println(demo.Metre, demo.Millimetre)
```

Output:

```
m mm
```

