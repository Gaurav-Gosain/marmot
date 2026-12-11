// Command switch prints a goroutine's own frames right after time.Sleep
// returns, while main waits on a channel, on a sync.Mutex the goroutine
// holds, or in its own time.Sleep. Each report must name main.report,
// main.<case> and runtime.goexit only, as gc does: a main.main frame means
// that the goroutine resumed with main's frame state (with
// MARMOT_WASM_FRAMES, each goroutine keeps its own frame stack across the
// switch).
package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"
)

var mu sync.Mutex

func report(tag string) {
	pcs := make([]uintptr, 64)
	n := runtime.Callers(1, pcs)
	fr := runtime.CallersFrames(pcs[:n])
	var names []string
	for {
		f, more := fr.Next()
		names = append(names, f.Function)
		// The first runtime frame ends the list: gc shows runtime.goexit
		// below runtime.main too, which is not what this test checks.
		if !more || strings.HasPrefix(f.Function, "runtime.") {
			break
		}
	}
	s := strings.Join(names, " < ")
	fmt.Println(tag, strings.Contains(s, "main.main") == false, s)
}

//go:noinline
func chanCase(done chan bool) {
	time.Sleep(20 * time.Millisecond)
	report("chan")
	done <- true
}

//go:noinline
func mutexCase(locked chan bool) {
	mu.Lock()
	locked <- true
	time.Sleep(20 * time.Millisecond)
	report("mutex")
	mu.Unlock()
}

//go:noinline
func sleepCase(done chan bool) {
	time.Sleep(20 * time.Millisecond)
	report("sleep")
	done <- true
}

func main() {
	report("warm")
	done := make(chan bool, 1)
	go chanCase(done)
	<-done
	locked := make(chan bool)
	go mutexCase(locked)
	<-locked
	mu.Lock()
	mu.Unlock()
	go sleepCase(done)
	time.Sleep(40 * time.Millisecond)
	<-done
}
