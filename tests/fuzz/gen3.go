package main

import (
	_ "embed"
	"fmt"
	"strings"
)

// Third generator (-ext3): control transfers and dynamic dispatch. Defers, panics and
// recover, runtime errors whose messages are compared, closures, method values,
// interfaces and type switches, generics, select over ready channels, runtime.Goexit,
// and indexes and slice bounds near loop edges and counters that enter at the largest int,
// where a wrongly removed bounds or nil check shows as a missing panic. Output never depends on goroutine scheduling: the
// concurrent parts print only sums and counts.

//go:embed ext3_decls.txt
var ext3Decls string

var ext3Imports = []string{"errors", "runtime", "sync"}

// ext3Uses keeps each ext3 import used whatever statements a program gets.
var ext3Uses = []string{"var _ = errors.Is", "var _ = runtime.Goexit", "var _ sync.Mutex"}

// ext3Tmpls are statement templates. $E and $F are int expressions over the program's
// variables (each the same expression at every use in one template), $K a count in 1..4,
// $D an offset in 0..2 and $L a label unique in the program.
var ext3Tmpls = []string{
	`fmt.Println(try(func() {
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
	fmt.Println("edge", t)
}))`,
	`{
	s := make([]int, $K)
	for i := range s {
		s[i] = i*7 + $E
	}
	fmt.Println(try(func() { fmt.Println("at", s[$F%($K+3)]) }))
	fmt.Println(try(func() { fmt.Println("idx", idx(s, $E%($K+2))) }))
}`,
	`{
	s := make([]int, $K)
	for i := range s {
		s[i] = i ^ $E
	}
	fmt.Println(try(func() {
		t := 0
		for i := 0; i <= len(s)-$D; i++ {
			t += s[i]
		}
		fmt.Println("sum", t)
	}))
	fmt.Println(try(func() {
		t := 0
		for i := len(s) - 2 + $D; i >= 0; i-- {
			t = t*3 + s[i]
		}
		fmt.Println("rev", t)
	}))
	fmt.Println(try(func() {
		var a [$K]int
		b := make([]int, $K+1-$D)
		for i := range a {
			b[i] = a[i] + i
		}
		fmt.Println("copy", b)
	}))
}`,
	`{
	s := make([]byte, 8)
	copy(s, "abcdefgh")
	lo, hi := $E%10, $F%10
	fmt.Println(try(func() { fmt.Println(string(s[lo:hi])) }))
	fmt.Println(try(func() { fmt.Println(len(s[lo:hi:8])) }))
	fmt.Println(try(func() { $slice }))
	str := "abcdefgh"
	fmt.Println(try(func() { $string }))
}`,
	`{
	var mm map[int]int
	if $E%2 == 0 {
		mm = map[int]int{}
	}
	fmt.Println(try(func() { mm[1] = 2; fmt.Println("len", len(mm)) }))
	d := $F % 3
	fmt.Println(try(func() { $div }))
}`,
	`{
	var p *rect
	if $E%2 == 0 {
		p = &rect{2, 3}
	}
	fmt.Println(try(func() { $ptr }))
	var q *sq
	fmt.Println(try(func() { fmt.Println("val", q.area()) }))
}`,
	`{
	var a any = $E
	if $F%3 == 0 {
		a = "str"
	}
	fmt.Println(try(func() { fmt.Println("int", a.(int)) }))
	fmt.Println(try(func() { fmt.Println("string", a.(string)) }))
	var sh shape = sq{2}
	if $E%2 == 0 {
		sh = &rect{1, 2}
	}
	fmt.Println(try(func() { fmt.Println("rect", sh.(*rect).w) }))
	fmt.Println(try(func() { fmt.Println("stringer", sh.(fmt.Stringer).String()) }))
}`,
	`{
	var a, b any = []int{$E}, 1
	if $F%2 == 0 {
		b = a
	}
	fmt.Println(try(func() { fmt.Println("eq", a == b) }))
	mk := map[any]int{}
	fmt.Println(try(func() { mk[[]int{1}] = 1 }))
	fmt.Println(try(func() { mk[[1]any{a}] = 2 }))
	fmt.Println("keys", len(mk))
}`,
	`{
	c := make(chan int, 1)
	if $E%2 == 0 {
		close(c)
	}
	fmt.Println(try(func() { c <- 1; fmt.Println("sent", len(c)) }))
	fmt.Println(try(func() { close(c) }))
	var nc chan int
	fmt.Println(try(func() { close(nc) }))
	v, ok := <-c
	fmt.Println("recv", v, ok)
}`,
	`{
	n := $E%4 - 2
	fmt.Println(try(func() { fmt.Println("make", len(make([]int, n))) }))
	fmt.Println(try(func() { fmt.Println("cap", cap(make([]int, 0, n+1))) }))
	fmt.Println(try(func() { $shift }))
	fmt.Println(try(func() { var arr [5]int; arr[$F%7] = 1; fmt.Println(arr) }))
}`,
	`fmt.Println("defers", deferOrder($E&7))
fmt.Println(func() (r int) {
	defer func() {
		if e := recover(); e != nil {
			r = -r - 1
			fmt.Println("rec", e)
		}
	}()
	defer func() { r += 10 }()
	r = $F
	if r%2 == 0 {
		panic(r)
	}
	return r * 2
}())`,
	`func() {
	x := $E
	defer fmt.Println("deferred x", x)
	for i := 0; i < $K; i++ {
		defer func(j int) { fmt.Println("d", i, j, x) }(x + i)
		if (x+i)%3 == 0 {
			defer fmt.Println("cond", i)
		}
	}
	x *= 2
}()`,
	`fmt.Println(try(func() { fmt.Println(viaHelper($E%2 == 0)) }))
fmt.Println(try(func() { repanic($F % 5) }))
fmt.Println(try(func() { errPanic($E & 7) }))
func() {
	defer func() {
		r := recover()
		err, ok := r.(error)
		var ce *codeErr
		fmt.Println("err", ok, ok && errors.Is(err, errBase), ok && errors.As(err, &ce))
	}()
	errPanic($F & 7)
}()
fmt.Println(try(func() { panic(nil) }))
fmt.Println(try(func() {
	defer func() { fmt.Println("inner", recover()) }()
	defer panic("second")
	panic("first")
}))`,
	`{
	done := make(chan string, 1)
	go func() {
		msg := "goexit"
		defer func() { done <- fmt.Sprint(msg, " ", recover() == nil) }()
		if $E%2 == 0 {
			runtime.Goexit()
		}
		msg = "returned"
	}()
	fmt.Println(<-done)
}`,
	`{
	mk := func(step int) func() int {
		c := 0
		return func() int {
			c += step
			return c
		}
	}
	f1, f2 := mk($E%5), mk(3)
	f1()
	fmt.Println("clos", f1(), f2(), f1())
	var fs []func() int
	for i := 0; i < $K; i++ {
		fs = append(fs, func() int { return i*$F + len(fs) })
	}
	t := 0
	for _, fn := range fs {
		t = t*7 + fn()
	}
	fmt.Println("loopvars", t)
}`,
	`{
	q := sq{$E % 7}
	r := &rect{$F % 5, 3}
	fa, fb := q.area, r.area
	q.s = 100
	r.w = 2
	fmt.Println("methods", fa(), fb(), sq.area(q), (*rect).area(r))
	var sh shape = named{sq{2}, "n"}
	fn := sh.area
	fmt.Println(fn(), sh.name(), shape.name(r))
}`,
	`{
	shapes := []shape{sq{$E % 4}, &rect{2, $F % 6}, named{sq{3}, "x"}}
	t := 0
	for i, sh := range shapes {
		switch v := sh.(type) {
		case sq:
			t += v.s + i
		case *rect:
			t += v.w*10 + v.h
		default:
			t += sh.area()
		}
		if r, ok := sh.(*rect); ok {
			r.h++
		}
	}
	fmt.Println("shapes", t, shapes[1].area())
	var a, b any = $E%3, $F%3
	fmt.Println(a == b, a != nil)
	var e1, e2 error = &codeErr{1}, &codeErr{1}
	fmt.Println(e1 == e2, e1.Error() == e2.Error())
}`,
	`{
	a := make(chan int, 4)
	b := make(chan int, 4)
	for i := 0; i < $K; i++ {
		a <- i + $E%5
		b <- i * 2
	}
	close(a)
	close(b)
	sum, n := 0, 0
	for a != nil || b != nil {
		select {
		case x, ok := <-a:
			if !ok {
				a = nil
				continue
			}
			sum += x
			n++
		case x, ok := <-b:
			if !ok {
				b = nil
				continue
			}
			sum += x * 3
			n++
		}
	}
	fmt.Println("select", sum, n)
	c := make(chan int, 1)
	for i := 0; i < 2; i++ {
		select {
		case c <- i:
			fmt.Println("sent", i)
		default:
			fmt.Println("full", i)
		}
	}
	select {
	case v := <-c:
		fmt.Println("got", v)
	default:
		fmt.Println("empty")
	}
}`,
	`{
	ch := make(chan int)
	quit := make(chan bool)
	go func() {
		for i := 0; i < $K; i++ {
			ch <- i * $E
		}
		close(quit)
	}()
	t := 0
$L:
	for {
		select {
		case v := <-ch:
			t += v
		case <-quit:
			break $L
		}
	}
	fmt.Println("sync", t)
}`,
	`{
	var mu sync.Mutex
	var wg sync.WaitGroup
	total, recs := 0, 0
	for w := 0; w < $K+1; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					mu.Lock()
					recs++
					mu.Unlock()
				}
			}()
			mu.Lock()
			total += w * $E
			mu.Unlock()
			s := make([]int, $K)
			_ = s[w]
		}()
	}
	wg.Wait()
	fmt.Println("wg", total, recs)
}`,
}

// tmpl emits template t line by line at the current indentation.
func (g *gen) tmpl(t, printName string) {
	// Each operand can panic. Evaluate the first in a separate statement
	// so recovery always observes the same operation in language mode.
	pair := func(prefix, a, b string) string {
		var before string
		if *flLang {
			before, a = "first := "+a+"; ", "first"
		}
		return before + printName + "(" + prefix + a + ", " + b + ")"
	}
	e := func() string {
		v := g.vars[g.r.Intn(len(g.vars))]
		return "int(" + g.expr(v, 1) + ")"
	}
	r := strings.NewReplacer("$E", e(), "$F", e(), "$K", fmt.Sprint(1+g.r.Intn(4)),
		"$D", fmt.Sprint(g.r.Intn(3)), "$L", fmt.Sprintf("l%d", len(g.lines)),
		"$slice", pair("", "len(s[:hi])", "s[lo]"),
		"$string", pair("", "str[lo:]", "str[hi]"),
		"$div", pair(`"div", `, "100/d", "100%d"),
		"$ptr", pair(`"ptr", `, "p.w", "p.area()"),
		"$shift", pair(`"shift", `, "1<<n", "-8>>n"))
	for _, l := range strings.Split(t, "\n") {
		g.emit("%s", r.Replace(l))
	}
}

func (g *gen) ext3Stmt() {
	if g.r.Intn(len(ext3Tmpls)+1) == 0 {
		g.ext3Generic()
		return
	}
	g.tmpl(ext3Tmpls[g.r.Intn(len(ext3Tmpls))], "fmt.Println")
}

// ext3Generic instantiates the generic helpers at one integer type.
func (g *gen) ext3Generic() {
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
	g.emit("\tfmt.Println(\"gen\", gsum(xs), gmax(xs[0], xs[1]))")
	g.emit("\tys := gmap(xs, func(x %s) string { return fmt.Sprint(x * 2) })", et)
	g.emit("\tfmt.Println(strings.Join(ys, \",\"))")
	g.emit("\tvar st stack[%s]", et)
	g.emit("\tfor _, x := range xs {")
	g.emit("\t\tst.push(x)")
	g.emit("\t}")
	g.emit("\tfor {")
	g.emit("\t\tx, ok := st.pop()")
	g.emit("\t\tif !ok {")
	g.emit("\t\t\tbreak")
	g.emit("\t\t}")
	g.emit("\t\tfmt.Print(x, \" \")")
	g.emit("\t}")
	g.emit("\tfmt.Println()")
	g.emit("}")
}

// ext3Final ends main with a panic nothing recovers, or an index that may be out of range.
func (g *gen) ext3Final() {
	v := g.anyVar()
	switch g.r.Intn(5) {
	case 0:
		g.emit("panic(fmt.Sprint(\"final \", %s))", v)
	case 1:
		g.emit("panic(&codeErr{int(%s)})", v)
	case 2:
		g.emit("panic(small(%s))", v)
	case 3:
		g.emit("fs := make([]int, 2)")
		g.emit("fmt.Println(fs[int(%s)&7])", v)
	default:
		g.emit("panic(fmt.Errorf(\"wrapped %%d: %%w\", %s, errBase))", v)
	}
}
