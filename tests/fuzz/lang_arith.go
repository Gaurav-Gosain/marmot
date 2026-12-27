package main

// The signed quotient of the minimum value and -1 wraps at the
// dividend's width. The shift count has a separate type and width.
func (g *gen) langDivision() {
	bits := []int{8, 16, 32, 64}[g.r.Intn(4)]
	count := []string{"uint64", "int64"}[g.r.Intn(2)]
	large := "1<<32 + 1"
	if bits == 64 {
		count = []string{"uint8", "int16", "uint32"}[g.r.Intn(3)]
		large = "65"
	}
	g.emit(`
//go:noinline
func langQuotient(a int%[1]d, divisor int64, count %[2]s) int64 {
	b := int%[1]d(divisor)
	q, r := a/b, a%%b
	return int64(q)*31 + int64(r)*17 + int64(q >> count) + int64(r << count)
}

func langDivision(x int64) int64 {
	minimum := int%[1]d(-1 << %[3]d)
	a := langQuotient(minimum, -1, %[3]d)
	b := langQuotient(int%[1]d(x), x | 1, %[4]s)
	c := langQuotient(minimum + %[5]d, -%[6]d, %[1]d)
	return a*13 + b*7 + c
}
`, bits, count, bits-1, large, 1+g.r.Intn(15), 2+g.r.Intn(7))
}

// Observe NaN by comparison and the sign of zero by its reciprocal.
// No NaN payload, hash order or formatted float enters the result.
func (g *gen) langNaN() {
	g.emit(`
//go:noinline
func langNaN(z %[1]s, x int64) int {
	nan := z / z
	v := %[1]s(x)
	lo, hi := min(v, nan, -v), max(nan, -v, v)
	values := []%[1]s{lo, hi, nan}
	m := map[%[1]s]int{}
	for i, f := range values {
		m[f] = i
	}
	result := len(m)
	if lo != lo && hi != hi {
		result += 10
	}
	if 1/min(z, -z) < 0 && 1/max(-z, z) > 0 {
		result += 100
	}
	alias := m
	clear(alias)
	clear(values[1:])
	if values[0] != values[0] && values[1] == z && values[2] == z {
		result += 1000
	}
	return result + len(m)*10000
}
`, []string{"float32", "float64"}[g.r.Intn(2)])
}
