// Caller(1) from a small function inlined into its caller, at two call lines
// of the same caller (dx review of frames): FuncForPC(pc) names the caller,
// and FuncForPC(pc).FileLine(pc) is the line Caller reports, as gc's inline
// mark gives. Also from 8 goroutines at once (Caller's lookup cache).
package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
)

type Mock struct{}

// Called reports its caller's name and whether FileLine agrees with Caller.
func (m *Mock) Called() (string, bool) {
	pc, _, line, ok := runtime.Caller(1)
	if !ok {
		return "?", false
	}
	f := runtime.FuncForPC(pc)
	_, fl := f.FileLine(pc)
	name := f.Name()
	return name[strings.LastIndex(name, ".")+1:], fl == line
}

type Obj struct {
	Mock
	n int
}

func (o *Obj) Two() []string {
	o.n++
	a, okA := o.Called()
	o.n += 2
	b, okB := o.Called()
	return []string{fmt.Sprint(a, " ", okA), fmt.Sprint(b, " ", okB)}
}

func main() {
	o := &Obj{}
	for _, s := range o.Two() {
		fmt.Println("first call site:", s)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	bad := 0
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := &Obj{}
			for i := 0; i < 2000; i++ {
				r := p.Two()
				if r[0] != "Two true" || r[1] != "Two true" {
					mu.Lock()
					bad++
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	fmt.Println("concurrent mismatches:", bad)
}
