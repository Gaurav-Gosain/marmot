package main

// Only calls update the trace. Neither source changes until both right
// operands are ready, even when the map and array swap their values.
func (g *gen) langOrder() {
	g.emit(`
//go:noinline
func langOrder(x int64) int64 {
	a := [4]int64{%[1]d: x}
	m := map[int]int64{%[1]d: x ^ %[2]d}
	var trace int64
	key := func(tag int64) int {
		trace = trace*10 + tag
		return %[1]d
	}
	a[key(1)], m[key(2)] = m[key(3)] + int64(key(4)), a[key(5)]
	return trace*97 + a[%[1]d]*31 + m[%[1]d]
}
`, g.r.Intn(4), 1+g.r.Intn(255))
}

// Ordered comparison must stop before a dynamic slice if an earlier
// field or element already differs. Equal prefixes must reach the panic.
func (g *gen) langCompare() {
	n := 2 + g.r.Intn(8)
	g.emit(`
//go:noinline
func langEqual[T comparable](a, b T) (result int64) {
	defer func() {
		if recover() != nil {
			result = 2
		}
	}()
	if a == b {
		return 1
	}
	return 0
}

func langCompare(x int64) int64 {
	type record struct {
		f %[1]s
		s string
		v any
	}
	var a [%[2]d]record
	a[%[3]d] = record{1, "same", x}
	b := a
	equal := langEqual(a, b)
	a[%[3]d].v = []int64{x}
	b = a
	reached := langEqual(a, b)
	b[%[3]d].s = "diff"
	field := langEqual(a, b)
	b = a
	var zero %[1]s
	b[%[4]d].f = zero / zero
	element := langEqual(a, b)
	return equal*1000 + reached*100 + field*10 + element
}
`, []string{"float32", "float64"}[g.r.Intn(2)], n, n-1, g.r.Intn(n-1))
}

// The append destination starts inside its source. A full slice expression
// forces a separate copy. Iteration then reads a snapshot as the array changes.
func (g *gen) langOverlap() {
	k := 1 + g.r.Intn(4)
	n := k + 2 + g.r.Intn(6)
	g.emit(`
func langOverlap(x int64) int64 {
	type item struct {
		p *int64
		tag int64
	}
	var a [%[1]d]item
	for i := range a {
		a[i] = item{new(x + int64(i)*%[4]d), int64(i)}
	}
	s := a[:]
	snapshot := [%[1]d]item(s)
	alias := (*[%[1]d]item)(s)
	grown := append(s[:%[2]d:%[2]d], s[:%[3]d]...)
	inplace := append(s[:%[2]d], s[:%[3]d]...)
	*inplace[%[2]d].p += %[5]d
	var sum int64
	for i, v := range a {
		if i+1 < len(a) {
			alias[i+1] = snapshot[0]
		}
		sum = sum*31 + *v.p + v.tag*7 + *grown[i].p + inplace[i].tag
	}
	return sum
}
`, n+k, k, n, 1+g.r.Intn(31), 1+g.r.Intn(9))
}

// All channel operands and the disabled send value run in order. Only the
// selected receive target runs. The two ready cases have equal effects.
func (g *gen) langSelect() {
	g.emit(`
func langSelect(x int64) int64 {
	var trace int64
	step := func(n int64) int {
		trace = trace*10 + n
		return %[1]d
	}
	channel := func(n int64, c chan int64) chan int64 {
		step(n)
		return c
	}
	a, b := make(chan int64, 1), make(chan int64, 1)
	a <- x
	b <- x
	var dst [3]int64
	select {
	case dst[step(6)] = <-channel(1, a):
	case channel(2, nil) <- int64(step(3)):
	case dst[step(7)] = <-channel(4, nil):
	case dst[step(6)] = <-channel(5, b):
	}
	return trace*%[2]d + dst[%[1]d] + int64(len(a)+len(b))
}
`, g.r.Intn(3), 1+g.r.Intn(31))
}
