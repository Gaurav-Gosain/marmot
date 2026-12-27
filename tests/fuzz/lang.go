package main

// Keep each observation independent so the reducer can drop whole experiments.
// Inputs come from the random statements in main.
func (g *gen) langCalls() {
	g.emit(`println("lang-unwind", langRecovered(int64(%s)))`, g.anyVar())
	g.emit(`println("lang-shapes", langShapes(int64(%s)))`, g.anyVar())
	g.emit(`println("lang-promoted", langPromoted(int64(%s)))`, g.anyVar())
	g.emit(`println("lang-loop", langLoop(int64(%s)))`, g.anyVar())
	g.emit(`println("lang-order", langOrder(int64(%s)))`, g.anyVar())
	g.emit(`println("lang-compare", langCompare(int64(%s)))`, g.anyVar())
	g.emit(`println("lang-overlap", langOverlap(int64(%s)))`, g.anyVar())
	g.emit(`println("lang-select", langSelect(int64(%s)))`, g.anyVar())
	g.emit(`println("lang-division", langDivision(int64(%s)))`, g.anyVar())
	g.emit(`println("lang-nan", langNaN(0, int64(%s)))`, g.anyVar())
	for exit, label := range []string{"continue", "break", "return", "goto", "inner", "exhaust"} {
		g.emit(`println("lang-range-%s", langRange(int64(%s), %d))`, label, g.anyVar(), exit)
	}
	g.emit(`println("lang-word", langDispatch(langWord(%s)))`, g.anyVar())
	g.emit(`println("lang-int64", langDispatch(int64(%s)))`, g.anyVar())
	g.emit(`println("lang-arrays", langArrays(int64(%s)))`, g.anyVar())
	g.emit(`println("lang-string", langString(byte(%s)))`, g.anyVar())
	g.emit("langWrap(int64(%s))", g.anyVar())
	g.emit(`println("lang-shift", langShift(int64(%[1]s), 63), langShift(int64(%[1]s), 64), langShift(int64(%[1]s), 1<<32 + %[2]d))`, g.anyVar(), 1+g.r.Intn(31))
	g.emit("langFloat(-0x1p63, 0x1p63-1024, 0x1p64-2048, -0x1p31, 0x1p31-128, 0x1p32-256)")
	g.emit(`println("lang-complex", langComplex(int8(%s), int8(%s)))`, g.anyVar(), g.anyVar())
}

// Exercise the yield protocol on exhaustion and on five different early exits.
// Defers belong to langRange, even when control leaves the loop via the iterator.
func (g *gen) langRange() {
	n := 4 + g.r.Intn(6)
	stop := 1 + g.r.Intn(n-2)
	g.emit(`
func langRange(x int64, exit int) (total int64) {
	calls := 0
	defer func() { total += int64(calls) }()
	iter := func(yield func(int, %[1]s) bool) {
		for i := 0; i < %[2]d; i++ {
			calls++
			if !yield(i, %[1]s(x + int64(i)*%[3]d)) {
				return
			}
		}
	}
outer:
	for pass := 0; pass < 2; pass++ {
		for i, v := range iter {
			defer func(w %[1]s) { total = total*31 + int64(w) }(v)
			if i == %[4]d {
				continue
			}
			total += int64(v) ^ int64(pass)
			if i == %[5]d {
				switch exit {
				case 0:
					continue outer
				case 1:
					break outer
				case 2:
					return total + 7
				case 3:
					goto done
				}
				if exit == 4 {
					break
				}
			}
		}
		total += 11
	}
	total ^= 13
done:
	return total + 17
}
`, types[g.r.Intn(len(types))].typ, n, 1+g.r.Intn(31), g.r.Intn(stop), stop)
}

// A bound value method copies its receiver. The pointer and the interface
// method value must still see subsequent writes through the embedded method set.
func (g *gen) langDispatch() {
	g.emit(`
type langWord %[1]s
type langNumber interface { langWord | int64 }
type langCell[T langNumber] struct { v T }

func (c langCell[T]) read() T { return c.v }
func (c *langCell[T]) change(x T) { c.v %[2]s x }

type langReader[T langNumber] interface { read() T }
type langEditor[T langNumber] interface {
	langReader[T]
	change(T)
}

func langCase[T langNumber](v any) int64 {
	switch y := v.(type) {
	case T:
		return int64(y) + 1
	case int64:
		return y - 2
	case []T:
		return int64(y[0]) ^ 3
	}
	return 4
}

//go:noinline
func langEdit[T langNumber](e langEditor[T], x T) int64 {
	read := e.read
	set := langEditor[T].change
	set(e, x)
	return int64(read())
}

func langDispatch[T langNumber](x T) int64 {
	c := langCell[T]{x}
	before := c.read
	change := c.change
	change(%[3]d)
	after := langEdit[T](&c, %[4]d)
	return langCase[T](before())*31 + langCase[T](after)*17 +
		langCase[T]([]T{c.read()}) + langCase[T](nil)
}
`, types[g.r.Intn(len(types))].typ, []string{"+=", "-=", "^="}[g.r.Intn(3)], 1+g.r.Intn(15), 16+g.r.Intn(15))
}

// Split the same slice two ways. One append must allocate, the other writes
// across its own source. An array conversion takes a snapshot, unlike a pointer.
func (g *gen) langArrays() {
	k := 1 + g.r.Intn(4)
	n := k + 2 + g.r.Intn(5)
	g.emit(`
func langArrays(x int64) int64 {
	type block struct { rows [2][%[1]d]%[2]s }
	var a block
	s := a.rows[0][:]
	for i := range s {
		s[i] = %[2]s(x + int64(i)*%[3]d)
	}
	a.rows[1] = [%[1]d]%[2]s(s)
	p := (*[%[1]d]%[2]s)(s)
	b := a
	grown := append(s[:%[4]d:%[4]d], s[:%[5]d]...)
	inplace := append(s[:%[4]d], s[:%[5]d]...)
	var sum int64
	for i, v := range inplace {
		sum = sum*31 + int64(v) - int64(grown[i])
	}
	copy(s, s[%[4]d:])
	clear(s[%[5]d:])
	if a != b && b.rows[0] == b.rows[1] {
		sum++
	}
	for i, v := range *p {
		sum = sum*17 + int64(max(v, grown[i])) - int64(min(v, a.rows[1][i]))
	}
	m := map[block]int64{a: sum, b: 7}
	alias := m
	sum ^= int64(len(m))
	clear(alias)
	return sum + m[a] + int64(len(m))
}
`, n+k, types[g.r.Intn(len(types))].typ, 1+g.r.Intn(11), k, n)
}

func (g *gen) langString() {
	bad := []string{"\xff", "\xc0\xaf", "\xed\xa0\x80", "\xf4\x90\x80\x80"}
	g.emit(`
func langString(b byte) int64 {
	s := %[1]q + string([]byte{b}) + "λ\xe2\x82"
	var sum int64
	for i, r := range s {
		sum = sum*%[2]d + int64(i) ^ int64(r)
	}
	return sum
}
`, bad[g.r.Intn(len(bad))], 17+g.r.Intn(31))
}

// Both operands of a shift are variables. Truncating count to 32 bits
// changes the result for a count whose high word is nonzero.
func (g *gen) langNumbers() {
	g.emit(`
//go:noinline
func langShift(x, count int64) uint64 {
	u := uint64(x) | 1
	return u << count ^ u >> count ^ uint64((x | -256) >> count)
}
`)
	g.emit("func langWrap(x int64) {")
	g.emit("\tdelta := x & 7 + 1")
	for _, bits := range []int{8, 16, 32, 64} {
		op := "+"
		if g.r.Intn(2) == 0 {
			g.emit("\tvar s%d int%d = 1<<%d - 1", bits, bits, bits-1)
			g.emit("\tvar u%d uint%d = 1<<%d - 1", bits, bits, bits)
		} else {
			op = "-"
			g.emit("\tvar s%d int%d = -1<<%d", bits, bits, bits-1)
			g.emit("\tvar u%d uint%d", bits, bits)
		}
		g.emit(`	println("lang-wrap-i%[1]d", s%[1]d %[2]s int%[1]d(delta), u%[1]d %[2]s uint%[1]d(delta))`, bits, op)
	}
	g.emit("}")
	// Use the previous representable value below each positive limit.
	// A conversion at the limit itself would be implementation-dependent.
	g.emit(`
//go:noinline
func langFloat(lo, hi, u float64, a, b, c float32) {
	println("lang-f64", int64(lo), int64(hi), uint64(u))
	println("lang-f32", int32(a), int32(b), uint32(c))
}
`)
	// Byte-sized components keep even the complex64 products exact.
	g.emit(`
func langComplex(x, y int8) int64 {
	a := complex(%[1]s(x), %[1]s(y))
	b := complex(%[1]s(y) + %[2]d, %[1]s(x) - %[3]d)
	c := a*b %[4]s a
	return int64(real(c)) << 32 ^ int64(imag(c))
}
`, []string{"float32", "float64"}[g.r.Intn(2)], 1+g.r.Intn(9), 1+g.r.Intn(9), []string{"+", "-"}[g.r.Intn(2)])
}
