// A pin taken through runtime.procPin (pulled by linkname, as
// github.com/bytedance/gopkg does) nests with the pin that sync.Pool takes
// inside Put and Get, as in gc's TestPool. Before, procPin was a global
// lock, and the nested pin deadlocked with the goroutine shown as running.
// Then a pool keeps its objects across one collection (the victim cache)
// and loses them at the next: before, no collection cleaned pools. Last,
// many goroutines share pools while GOMAXPROCS is 4, so pins land on
// different Ps.
package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
	_ "unsafe"
)

//go:linkname procPin runtime.procPin
func procPin() int

//go:linkname procUnpin runtime.procUnpin
func procUnpin()

func main() {
	var p sync.Pool
	pid := procPin()
	p.Put("a")
	p.Put("b")
	a, b, c := p.Get(), p.Get(), p.Get()
	procUnpin()
	fmt.Println(a, b, c, pid >= 0 && pid < runtime.GOMAXPROCS(0))

	old := debug.SetGCPercent(-1)
	var q sync.Pool
	for i := 0; i < 100; i++ {
		q.Put("c")
	}
	runtime.GC()
	one := q.Get() != nil
	runtime.GC()
	fmt.Println("after one GC:", one, "after two:", q.Get() == nil)
	debug.SetGCPercent(old)

	runtime.GOMAXPROCS(4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	pools := make([]sync.Pool, 4)
	for i := range pools {
		pools[i].New = func() any { return new(int) }
	}
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n := 0
			for i := 0; i < 20000; i++ {
				q := &pools[i%len(pools)]
				x := q.Get().(*int)
				*x = i
				n += *x & 1
				q.Put(x)
				if i%5000 == 0 {
					runtime.Gosched()
				}
			}
			mu.Lock()
			total += n
			mu.Unlock()
		}()
	}
	wg.Wait()
	fmt.Println("total", total)
}
