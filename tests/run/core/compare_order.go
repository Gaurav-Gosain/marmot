// An earlier mismatch skips a comparison that would panic. The same
// uncomparable value must still panic if all earlier parts match.
package main

type row struct {
	n float64
	s string
	v any
}

func outcome(f func() bool) (s string) {
	defer func() {
		if recover() != nil {
			s = "panic"
		}
	}()
	if f() {
		return "true"
	}
	return "false"
}

func compare[T comparable](label string, a, b T) {
	eq := outcome(func() bool { return a == b })
	ne := outcome(func() bool { return a != b })
	match := outcome(func() bool {
		switch a {
		case b:
			return true
		}
		return false
	})
	println(label, eq, ne, match)
}

// Six rows still fit in the inline comparison. Seven use typeequal.
func array[T [2]row | [3]row | [4]row | [5]row | [6]row | [7]row](a T, cmp func(string, T, T)) {
	println("length", len(a))
	last := len(a) - 1
	a[last] = row{1, "same", 7}
	cmp("equal", a, a)
	a[last].v = []int{7}
	b := a
	b[0].n++
	cmp("element", a, b)
	b = a
	b[last].s = "diff"
	cmp("field", a, b)
	b = a
	b[last].v = "other"
	cmp("dynamic type", a, b)
	cmp("reached", a, a)
	a[0].v = []int{1}
	b = a
	b[last].n++
	cmp("slice first", a, b)
}

type values []int

func (values) mark() {}

type nested struct {
	i int
	a [2]struct {
		x any
		y interface{ mark() }
	}
}

//go:noinline
func direct(a, b nested) bool { return a == b }

func main() {
	a := row{1, "same", []int{1}}
	b := a
	b.s = "diff"
	compare("struct", a, b)
	compare("struct reached", a, a)

	array([2]row{}, compare)
	array([3]row{}, compare)
	array([4]row{}, compare)
	array([5]row{}, compare)
	array([6]row{}, compare)
	array([7]row{}, compare)

	var x nested
	x.a[1].y = values{1}
	y := x
	y.i++
	println("outer", outcome(func() bool { return direct(x, y) }))
	y = x
	y.a[0].x = 1
	compare("inner element", x, y)
	y = x
	y.a[1].x = "different"
	compare("inner field", x, y)
	compare("nonempty reached", x, x)

	// A map must hash the whole key, even when the first field differs.
	key := row{1, "key", 1}
	m := map[row]int{key: 7}
	println("key", m[key], m[row{2, "key", 1}])
	println("hash", outcome(func() bool { return m[row{2, "key", []int{1}}] != 0 }))
}
