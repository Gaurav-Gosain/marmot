// runtime.NumCgoCall counts the calls into C, as in gc: 100 calls on one
// goroutine add 100, and 4 goroutines with 250 each add 1000 more.
package main

/*
static int add1(int x) { return x + 1; }
*/
import "C"

import (
	"fmt"
	"runtime"
	"sync"
)

func main() {
	before := runtime.NumCgoCall()
	s := 0
	for i := range 100 {
		s += int(C.add1(C.int(i)))
	}
	mid := runtime.NumCgoCall()
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 250 {
				C.add1(C.int(i))
			}
		}()
	}
	wg.Wait()
	after := runtime.NumCgoCall()
	fmt.Println("sum", s)
	fmt.Println("one goroutine, 100 calls:", mid-before)
	fmt.Println("four goroutines, 1000 calls:", after-mid)
}
