// //marmot:target functions whose results do not fit in registers (two
// [8]int32, a struct of five words): their dispatcher cannot tail call the
// copy, so it makes a plain call, and its frame is elided as a wrapper:
// runtime.Caller inside the function still names its Go caller.
package main

import (
	"fmt"
	"runtime"
)

func caller() string {
	pc, _, line, _ := runtime.Caller(2)
	return fmt.Sprintf("%s:%d", runtime.FuncForPC(pc).Name(), line)
}

//marmot:target x86-64-v3
//go:noinline
func lanes(x int32) ([8]int32, [8]int32, string) {
	var a, b [8]int32
	for i := range a {
		a[i] = x + int32(i)
		b[i] = x * int32(i+1)
	}
	return a, b, caller()
}

type five struct {
	p          *int
	a, b, c, d int
}

//marmot:target x86-64-v3
//go:noinline
func makeFive(p *int, n int) five {
	return five{p, n, n * 2, n * 3, len(caller())}
}

//marmot:target x86-64-v3
//go:noinline
func fits(n int) (int, int, string) {
	return n, -n, caller()
}

func main() {
	a, b, where := lanes(3)
	fmt.Println(a, b, where)
	v := 7
	f := makeFive(&v, 4)
	fmt.Println(*f.p, f.a, f.b, f.c, f.d > 0)
	x, y, w := fits(5)
	fmt.Println(x, y, w)
	g := lanes
	a, _, where = g(-2)
	fmt.Println(a, where)
}
