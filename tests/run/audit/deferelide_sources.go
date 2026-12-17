// Defer record elision (MARMOT_DEFERELIDE) drops a frame's _defer record
// when its may-panic analysis says nothing can panic while a deferred call
// is pending. Each case below has one panic source inside such a frame and
// a deferred call that cannot panic. The deferred call must run while the
// panic unwinds, so marks is 1 in every line. The expected output is gc's.
package main

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"unsafe"
)

var marks int

func mark() { marks++ }

type pt struct{ x, y int }

type str struct{}

func (str) String() string { return "s" }

func try(name string, f func()) {
	defer func() {
		r := recover()
		fmt.Printf("%-16s marks=%d recovered=%v\n", name, marks, r != nil)
	}()
	marks = 0
	f()
}

//go:noinline
func nilDeref(p *int) int { defer mark(); return *p }

//go:noinline
func nilField(p *pt) int { defer mark(); return p.y }

//go:noinline
func nilStore(p *int) { defer mark(); *p = 1 }

//go:noinline
func nilArrayPtr(p *[4]int) int { defer mark(); return p[2] }

//go:noinline
func index(s []int, i int) int { defer mark(); return s[i] }

//go:noinline
func arrIndex(a [4]int, i int) int { defer mark(); return a[i] }

//go:noinline
func strIndex(s string, i int) byte { defer mark(); return s[i] }

//go:noinline
func sliceExpr(s []int, i, j int) []int { defer mark(); return s[i:j] }

//go:noinline
func toArray(s []int) [4]int { defer mark(); return [4]int(s) }

//go:noinline
func toArrayPtr(s []int) *[4]int { defer mark(); return (*[4]int)(s) }

//go:noinline
func div(a, b int) int { defer mark(); return a / b }

//go:noinline
func rem(a, b int) int { defer mark(); return a % b }

//go:noinline
func divU8(a, b uint8) uint8 { defer mark(); return a / b }

//go:noinline
func minDiv(a, b int) int { defer mark(); return a / b }

//go:noinline
func shift(a, n int) int { defer mark(); return a << n }

//go:noinline
func shiftRight(a int, n int8) int { defer mark(); return a >> n }

//go:noinline
func mapWrite(m map[int]int) { defer mark(); m[1] = 1 }

//go:noinline
func assert(x any) int { defer mark(); return x.(int) }

//go:noinline
func send(c chan int) { defer mark(); c <- 1 }

//go:noinline
func closeC(c chan int) { defer mark(); close(c) }

//go:noinline
func callNil(f func()) { defer mark(); f() }

//go:noinline
func callIface(s fmt.Stringer) string { defer mark(); return s.String() }

//go:noinline
func uslice(p *int, n int) []int { defer mark(); return unsafe.Slice(p, n) }

//go:noinline
func ustring(p *byte, n int) string { defer mark(); return unsafe.String(p, n) }

//go:noinline
func makeNeg(n int) []int { defer mark(); return make([]int, n) }

//go:noinline
func makeCap(n, c int) []int { defer mark(); return make([]int, n, c) }

//go:noinline
func makeChanNeg(n int) chan int { defer mark(); return make(chan int, n) }

//go:noinline
func makeMapNeg(n int) map[int]int { defer mark(); return make(map[int]int, n) }

//go:noinline
func cmpIface(a, b any) bool { defer mark(); return a == b }

//go:noinline
func appendZero(s []struct{}) []struct{} { defer mark(); return append(s, struct{}{}) }

// T is 1 MiB, so a slice of 1<<28 of them claims 2^48 bytes: more than
// maxAlloc on every target (1<<47, or 1<<32 on wasm).
type T [1 << 20]byte

//go:noinline
func appendBig(s []T) []T { defer mark(); return append(s, T{}) }

//go:noinline
func appendBigSpread(s []T) []T { defer mark(); return append(s, s[:1]...) }

// append(s, t...) of a parameter has no Slice instruction before the
// append, so only the append itself can panic here.
//
//go:noinline
func appendDirect(s, t []T) []T { defer mark(); return append(s, t...) }

//go:noinline
func appendString(b []byte, s string) []byte { defer mark(); return append(b, s...) }

func deref(p *int) int { return *p }

//go:noinline
func viaCallee(p *int) int { defer mark(); return deref(p) }

// viaAlloc runs first and gives deref a non-nil argument, so its summary
// for that context says no panic. viaParam must not reuse it.
//
//go:noinline
func viaAlloc() int { defer mark(); x := new(int); return deref(x) }

//go:noinline
func viaParam(p *int) int { defer mark(); q := p; return deref(q) }

func rec(n int, p *int) int {
	if n == 0 {
		return *p
	}
	return rec(n-1, p)
}

//go:noinline
func viaRec(p *int) int { defer mark(); return rec(3, p) }

func boom() { panic("boom") }

// deferringCallee has no instruction that panics, but its deferred call
// does.
func deferringCallee() { defer boom() }

//go:noinline
func viaDeferringCallee() { defer mark(); deferringCallee() }

// ra and rb call each other. Analyzing viaA reaches rb while ra is still
// in progress; rb's summary must not say "no panic" because of that.
func ra(n int) int {
	if n > 0 {
		return rb(n - 1)
	}
	panic("ra")
}

func rb(n int) int { return ra(n) }

//go:noinline
func viaA() int { defer mark(); return ra(1) }

//go:noinline
func viaB() int { defer mark(); return rb(0) }

//go:noinline
func deferClose(c chan int) { defer mark(); defer close(c) }

// closurePanics defers a closure whose body panics when it runs at return.
//
//go:noinline
func closurePanics() { defer mark(); defer func() { boom() }() }

// closureDefers defers a closure that itself defers a call that panics.
// The closure's own instructions cannot panic.
//
//go:noinline
func closureDefers() { defer mark(); defer func() { defer boom() }() }

//go:noinline
func deferPanics() { defer mark(); defer boom() }

//go:noinline
func closureDefer(p *int) int {
	x := 0
	defer func() { x++; marks++ }()
	return *p + x
}

func exiter() { runtime.Goexit() }

//go:noinline
func goexit() { defer mark(); runtime.Goexit() }

//go:noinline
func viaGoexit() { defer mark(); exiter() }

func inGoroutine(name string, f func()) {
	marks = 0
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		f()
	}()
	wg.Wait()
	fmt.Printf("%-16s marks=%d\n", name, marks)
}

// big has a 64 KiB frame: calling it from a new goroutine grows the stack
// while mark is pending.
//
//go:noinline
func big(i int) byte {
	var b [64 << 10]byte
	b[100] = byte(i)
	return b[100]
}

//go:noinline
func growStack() byte { defer mark(); return big(7) }

//go:noinline
func spin(n int) int {
	defer mark()
	s := 0
	for i := 0; i < n; i++ {
		s += i ^ (s >> 3)
	}
	return s
}

func main() {
	var nilp *int
	var nilpt *pt
	var nila *[4]int
	var nilm map[int]int
	var nilf func()
	var nils fmt.Stringer
	closed := make(chan int)
	close(closed)
	var x int
	var z struct{}
	var t T
	var b byte

	try("nil deref", func() { nilDeref(nilp) })
	try("nil field", func() { nilField(nilpt) })
	try("nil store", func() { nilStore(nilp) })
	try("nil array ptr", func() { nilArrayPtr(nila) })
	try("index", func() { index([]int{1}, 5) })
	try("array index", func() { arrIndex([4]int{}, 9) })
	try("string index", func() { strIndex("ab", 3) })
	try("slice expr", func() { sliceExpr([]int{1, 2}, 2, 1) })
	try("to array", func() { toArray([]int{1}) })
	try("to array ptr", func() { toArrayPtr([]int{1}) })
	try("div zero", func() { div(1, 0) })
	try("rem zero", func() { rem(1, 0) })
	try("div u8 zero", func() { divU8(1, 0) })
	try("minint/-1", func() { fmt.Println(minDiv(math.MinInt, -1)) })
	try("shift neg", func() { shift(1, -1) })
	try("shift neg int8", func() { shiftRight(1, -2) })
	try("nil map write", func() { mapWrite(nilm) })
	try("type assert", func() { assert("x") })
	try("closed send", func() { send(closed) })
	try("close closed", func() { closeC(closed) })
	try("close nil", func() { closeC(nil) })
	try("nil func", func() { callNil(nilf) })
	try("nil iface call", func() { callIface(nils) })
	try("iface call ok", func() { fmt.Println(callIface(str{})) })
	try("unsafe.Slice", func() { uslice(&x, -1) })
	try("unsafe.String", func() { ustring(nil, 1) })
	try("make neg", func() { makeNeg(-1) })
	try("make len>cap", func() { makeCap(2, 1) })
	try("make chan neg", func() { makeChanNeg(-1) })
	try("make map neg", func() { fmt.Println(len(makeMapNeg(-1))) })
	try("cmp iface", func() { cmpIface([]int{}, []int{}) })
	try("append zero", func() { appendZero(unsafe.Slice(&z, math.MaxInt)) })
	try("append big", func() { appendBig(unsafe.Slice(&t, 1<<28)) })
	try("append spread", func() { appendBigSpread(unsafe.Slice(&t, 1<<28)) })
	try("append direct", func() { appendDirect(unsafe.Slice(&t, 1<<28), unsafe.Slice(&t, 1)) })
	try("append string", func() { appendString(unsafe.Slice(&b, 1<<48), "x") })
	try("via callee", func() { viaCallee(nilp) })
	try("via alloc", func() { fmt.Println(viaAlloc()) })
	try("via param", func() { viaParam(nilp) })
	try("via recursion", func() { viaRec(nilp) })
	try("defer panics", func() { deferPanics() })
	try("closure defer", func() { closureDefer(nilp) })
	try("deferring callee", func() { viaDeferringCallee() })
	try("recursion a", func() { viaA() })
	try("recursion b", func() { viaB() })
	try("defer close", func() { deferClose(closed) })
	try("closure panics", func() { closurePanics() })
	try("closure defers", func() { closureDefers() })
	inGoroutine("goexit", goexit)
	inGoroutine("via goexit", viaGoexit)
	inGoroutine("stack growth", func() { growStack() })
	done := make(chan bool)
	go func() {
		for {
			select {
			case <-done:
				return
			default:
				runtime.GC()
			}
		}
	}()
	inGoroutine("preempted", func() { spin(50_000_000) })
	close(done)
}
