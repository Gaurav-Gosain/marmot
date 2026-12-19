package main

import "strings"

// Fourth generator (-ext3 under -interp): the shapes of gen3.go with only what the go/ssa
// interpreter's standard library has (sync.Mutex, no fmt, no runtime.Goexit). Output goes
// through println. A recovered panic prints only that it happened: the interpreter's runtime
// error messages differ from gc's. Defers, recover in named results, panics again from a
// deferred call, closures, method values, embedding, type switches, generics, select over
// ready channels, goroutines under a mutex, and bounds, nil and division checks.

var extiDecls = `type shape interface {
	area() int
	name() string
}

type sq struct{ s int }

func (q sq) area() int    { return q.s * q.s }
func (q sq) name() string { return "sq" }

type rect struct{ w, h int }

func (r *rect) area() int    { return r.w * r.h }
func (r *rect) name() string { return "rect" }

type named struct {
	sq
	tag string
}

type small int16

type number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

func gsum[T number](xs []T) T {
	var s T
	for _, x := range xs {
		s += x
	}
	return s
}

func gmax[T number](a, b T) T {
	if a > b {
		return a
	}
	return b
}

func gmap[T, U any](xs []T, f func(T) U) []U {
	out := make([]U, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

type stack[T any] struct{ xs []T }

func (s *stack[T]) push(x T) { s.xs = append(s.xs, x) }

func (s *stack[T]) pop() (T, bool) {
	var z T
	if len(s.xs) == 0 {
		return z, false
	}
	x := s.xs[len(s.xs)-1]
	s.xs = s.xs[:len(s.xs)-1]
	return x, true
}

// tryi runs f and returns 1 when f panicked.
func tryi(f func()) (p int) {
	defer func() {
		if recover() != nil {
			p = 1
		}
	}()
	f()
	return 0
}

// deferOrder defers n closures that fold the loop variable into the named result.
func deferOrder(n int) (res int) {
	for i := 0; i < n; i++ {
		defer func() { res = res*3 + i }()
	}
	return 1
}

// indirectRecover is not called directly by a deferred function, so recover returns nil.
func indirectRecover() any { return recover() }

func viaHelper(p bool) (n int) {
	defer func() {
		if indirectRecover() == nil {
			n += 10
		}
	}()
	if p {
		panic("not recovered by helper")
	}
	return 1
}

func repanic(k int) {
	defer func() {
		r := recover()
		panic(r.(int) + 1)
	}()
	panic(k)
}

func recoverResult(x int) (r int) {
	defer func() {
		if v := recover(); v != nil {
			r = -v.(int)
		}
	}()
	if x%3 == 0 {
		panic(x + 1)
	}
	return x * 2
}

func counter(start int) func() int {
	n := start
	return func() int {
		n += 3
		return n
	}
}

func nested(k int) (out int) {
	defer func() { out = out*10 + 1 }()
	func() {
		defer func() { out = out*10 + 2 }()
		if k%2 == 0 {
			defer func() { recover() }()
			panic(k)
		}
		out = 5
	}()
	return out + 7
}

// threeDefers has open-coded defers that always run and one under a branch. No two of
// them commute, so a wrong order changes the result.
func threeDefers(x int) (r int) {
	defer func() { r = r*2 + 1 }()
	if x%2 == 0 {
		defer func() { r -= 7 }()
	}
	defer func() { r = r * r % 1000 }()
	r = x % 100
	return r
}

//go:noinline
func idx(s []int, i int) int { return s[i] }
`

var extiTmpls = []string{
	`println(tryi(func() {
	s := make([]int, $K)
	t := 0
	p := int(^uint(0)>>1) - $D
	for {
		i := p + 1
		if i >= len(s) {
			break
		}
		t += s[i] + 1
		if t > 100 {
			break
		}
		p = i
	}
	println("edge", t)
}))`,
	`{
	s := make([]int, $K)
	for i := range s {
		s[i] = i*7 + $E
	}
	println(tryi(func() { println("at", s[$F%($K+3)]) }))
	println(tryi(func() { println("idx", idx(s, $E%($K+2))) }))
}`,
	`{
	s := make([]byte, 8)
	copy(s, "abcdefgh")
	lo, hi := $E%10, $F%10
	println(tryi(func() { println(string(s[lo:hi])) }))
	println(tryi(func() { println(len(s[lo:hi:8])) }))
	str := "abcdefgh"
	println(tryi(func() { println(str[lo:], str[hi]) }))
}`,
	`{
	var mm map[int]int
	if $E%2 == 0 {
		mm = map[int]int{}
	}
	println(tryi(func() { mm[1] = 2; println("len", len(mm)) }))
	d := $F % 3
	println(tryi(func() { println("div", 100/d, 100%d) }))
}`,
	`{
	var p *rect
	if $E%2 == 0 {
		p = &rect{2, 3}
	}
	println(tryi(func() { println("ptr", p.w, p.area()) }))
	var q *sq
	println(tryi(func() { println("val", q.area()) }))
}`,
	`{
	var a any = $E
	if $F%3 == 0 {
		a = "str"
	}
	println(tryi(func() { println("int", a.(int)) }))
	println(tryi(func() { println("string", a.(string)) }))
	var sh shape = sq{2}
	if $E%2 == 0 {
		sh = &rect{1, 2}
	}
	println(tryi(func() { println("rect", sh.(*rect).w) }))
	switch v := a.(type) {
	case int:
		println("type int", v)
	case string:
		println("type string", v)
	default:
		println("type other")
	}
}`,
	`println("defers", deferOrder($K), viaHelper(false), tryi(func() { viaHelper(true) }), nested($F), threeDefers($E), threeDefers($F))`,
	`println("recover", recoverResult($E), tryi(func() { repanic($K) }))`,
	`{
	c := counter($E)
	d := counter($F)
	println("closures", c(), d(), c(), d())
	fs := make([]func() int, $K)
	for i := range fs {
		fs[i] = func() int { return i * $K }
	}
	t := 0
	for _, f := range fs {
		t = t*5 + f()
	}
	println("loopvars", t)
}`,
	`{
	var shs []shape
	shs = append(shs, sq{$K}, &rect{$K, 3}, named{sq{$D + 1}, "n"})
	t := 0
	for _, s := range shs {
		m := s.area
		t = t*7 + m() + len(s.name())
	}
	f := sq{$K}.area
	g := (&rect{2, $K}).area
	println("methods", t, f(), g())
}`,
	`{
	c1 := make(chan int, 1)
	c2 := make(chan int, 1)
	if $E%2 == 0 {
		c1 <- $K
	} else {
		c2 <- $K
	}
	select {
	case v := <-c1:
		println("c1", v)
	case v := <-c2:
		println("c2", v)
	}
	select {
	case v := <-c1:
		println("c1 again", v)
	default:
		println("none")
	}
}`,
	`{
	var mu sync.Mutex
	sum := 0
	done := make(chan bool)
	for w := 0; w < $K+1; w++ {
		go func() {
			mu.Lock()
			sum += w * $K
			mu.Unlock()
			done <- true
		}()
	}
	for w := 0; w < $K+1; w++ {
		<-done
	}
	println("workers", sum)
}`,
}

func (g *gen) extiStmt() {
	if g.r.Intn(len(extiTmpls)+1) == 0 {
		g.extiGeneric()
		return
	}
	g.tmpl(extiTmpls[g.r.Intn(len(extiTmpls))])
}

// extiGeneric instantiates the generic helpers at one integer type.
func (g *gen) extiGeneric() {
	t := types[g.r.Intn(len(types))]
	et := t.typ
	if et == "int16" && g.r.Intn(2) == 0 {
		et = "small"
	}
	var xs []string
	for range 2 + g.r.Intn(4) {
		xs = append(xs, g.lit(t))
	}
	g.emit("{")
	g.emit("\txs := []%s{%s}", et, strings.Join(xs, ", "))
	g.emit("\tprintln(\"gen\", gsum(xs), gmax(xs[0], xs[1]))")
	g.emit("\tys := gmap(xs, func(x %s) int64 { return int64(x) * 2 })", et)
	g.emit("\tfor _, y := range ys {")
	g.emit("\t\tprint(y, \" \")")
	g.emit("\t}")
	g.emit("\tvar st stack[%s]", et)
	g.emit("\tfor _, x := range xs {")
	g.emit("\t\tst.push(x)")
	g.emit("\t}")
	g.emit("\tfor {")
	g.emit("\t\tx, ok := st.pop()")
	g.emit("\t\tif !ok {")
	g.emit("\t\t\tbreak")
	g.emit("\t\t}")
	g.emit("\t\tprint(x, \" \")")
	g.emit("\t}")
	g.emit("\tprintln()")
	g.emit("}")
}
