// Defers in the yield function must outlive each call to yield.
package main

import "runtime"

func iter(yield func(int) bool) {
	for i := 1; i <= 3; i++ {
		if !yield(i) {
			return
		}
	}
}

var trace int

type digit int

func (d *digit) record() {
	trace = trace*10 + int(*d)
}

func record(p *int) {
	trace = trace*10 + *p
}

//go:noinline
func churn(n int) int {
	var buf [1024]int
	for i := range buf {
		buf[i] = n + i
	}
	if n == 0 {
		runtime.GC()
		return buf[1]
	}
	return buf[churn(n-1)]
}

//go:noinline
func saved() {
	for i := range iter {
		d := digit(i)
		method := d.record
		defer method()
		d += 1
		x := i
		defer record(&x)
		x += 2
		defer func() { trace = trace*10 + i }()
		i += 3
	}
	println(churn(24))
}

//go:noinline
func both() (sum int) {
	defer func() { sum += 1000 }()
	for i := range iter {
		for j := range 2 {
			defer func(v int) { sum = sum*10 + v }(i + j)
		}
	}
	return 1
}

func main() {
	saved()
	println(trace)
	println(both())
}
