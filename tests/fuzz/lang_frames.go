package main

// The first recover replaces the panic. The second writes both a scalar
// and a pointer result. A final defer must see the replacement pointer.
func (g *gen) langUnwind() {
	g.emit(`
type langFault struct { code int64 }
func (*langFault) Error() string { return "fault" }

//go:noinline
func langUnwind(x int64) (total int64, p *langFault) {
	p = &langFault{x}
	defer func() {
		total = total*31 + p.code
		p.code += %[1]d
	}()
	defer func() {
		if e, ok := recover().(*langFault); ok {
			total += e.code
			p = e
		}
	}()
	defer func() {
		e := recover().(*langFault)
		total = e.code ^ %[2]d
		panic(&langFault{e.code + %[3]d})
	}()
	panic(p)
}

func langRecovered(x int64) int64 {
	n, p := langUnwind(x)
	return n*17 + p.code
}
`, 1+g.r.Intn(31), 1+g.r.Intn(63), 1+g.r.Intn(15))
}

// Bind a method with its own type argument on an aliased receiver.
// The returned closure must retain both layouts after its caller returns.
func (g *gen) langAlias() {
	g.emit(`
type langBox[T any] struct { v T }
type langAlias[T any] = langBox[T]

func (b langBox[T]) pair[U any](u U) func() (T, *U) {
	p := new(u)
	return func() (T, *U) { return b.v, p }
}

//go:noinline
func langBind[T, U any](v, next T, u U) func() (T, *U) {
	b := langAlias[T]{v}
	makePair := b.pair[U]
	b.v = next
	return makePair(u)
}

func langShapes(x int64) int64 {
	type row [%[1]d]int64
	r := row{0: x, %[2]d: x + %[3]d}
	a := langBind(%[4]s(x), 0, r)
	b := langBind(&r, nil, "shape")
	r[0]++
	small, snapshot := a()
	live, text := b()
	return int64(small)*31 + snapshot[0]*17 + snapshot[%[2]d] + live[0]*7 + int64(len(*text))
}
`, 5+g.r.Intn(12), 1+g.r.Intn(4), 1+g.r.Intn(31), types[g.r.Intn(len(types))].typ)
}

// Method values retain their original receiver. Method expressions follow
// the replacement field, including when that field holds an interface.
func (g *gen) langPromoted() {
	g.emit(`
type langBase struct { n int64 }
func (b langBase) value() int64 { return b.n }
func (b *langBase) add(k int64) int64 { b.n += k; return b.n }

type langPtr struct { *langBase }
type langAdder interface { add(int64) int64 }
type langIface struct { langAdder }

//go:noinline
func langPromoted(x int64) int64 {
	a, b := &langBase{x}, &langBase{x ^ %[1]d}
	p := langPtr{a}
	i := langIface{p}
	copyValue, bound, through := p.value, p.add, i.add
	p.langBase = b
	i.langAdder = p
	first := bound(%[2]d)
	second := through(%[3]d)
	third := langPtr.add(p, %[4]d)
	last := langIface.add(i, %[5]d)
	return (((copyValue()*31 + first)*31 + second)*31 + third)*31 + last
}
`, 1+g.r.Intn(63), 1+g.r.Intn(9), 1+g.r.Intn(9), 1+g.r.Intn(9), 1+g.r.Intn(9))
}

// The jump leaves an inner loop. Both paths keep an address and a
// closure for the same iteration, then mutate the variable via that address.
func (g *gen) langLoopCells() {
	n := 4 + g.r.Intn(6)
	g.emit(`
//go:noinline
func langCells(x int64) ([]func() int64, []*int64) {
	var fs []func() int64
	var ps []*int64
	limit := int64(%[1]d)
outer:
	for i := range limit {
		limit = 1
		ps = append(ps, &i)
		fs = append(fs, func() int64 { return i + x })
		for j := range 2 {
			if i == %[2]d {
				continue outer
			}
			if j == 1 {
				goto update
			}
		}
	update:
		i += %[3]d
	}
	return fs, ps
}

func langLoop(x int64) int64 {
	fs, ps := langCells(x)
	var sum int64
	for i, f := range fs {
		*ps[i] += int64(i) + 1
		sum = sum*31 + f()
	}
	return sum
}
`, n, g.r.Intn(n), 2+g.r.Intn(13))
}
