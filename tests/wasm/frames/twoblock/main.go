// Command twoblock has two goroutines block at different lines. After both
// wake, the block profile and each goroutine's own stack must name its own
// line (with MARMOT_WASM_FRAMES, the site of a blocked goroutine must not
// change while another runs).
package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
)

var la, lb int

// stacks holds what check found; main prints it in a fixed order.
var stacks [2]string

func check(i int, want int) {
	buf := make([]byte, 4096)
	n := runtime.Stack(buf, false)
	s := string(buf[:n])
	if strings.Contains(s, fmt.Sprintf("main.go:%d", want)) {
		s = ""
	}
	stacks[i] = s
}

func a(ch chan int, done chan bool) {
	_, _, la, _ = runtime.Caller(0)
	<-ch
	check(0, la+2) // the stack is taken two lines below the Caller
	done <- true
}

func b(ch chan int, done chan bool) {
	_, _, lb, _ = runtime.Caller(0)
	<-ch
	check(1, lb+2)
	done <- true
}

func main() {
	// The first runtime.Caller builds the pc table, which can take longer
	// than the sleep below: build it now, so that both goroutines block.
	runtime.Caller(0)
	runtime.SetBlockProfileRate(1)
	ca, cb, done := make(chan int), make(chan int), make(chan bool)
	go a(ca, done)
	go b(cb, done)
	time.Sleep(20 * time.Millisecond)
	cb <- 1
	ca <- 1
	<-done
	<-done
	bad := false
	for i, who := range []string{"a", "b"} {
		fmt.Println(who, "stack has its line", stacks[i] == "")
		if stacks[i] != "" {
			fmt.Println(stacks[i])
			bad = true
		}
	}
	recs := make([]runtime.BlockProfileRecord, 64)
	n, _ := runtime.BlockProfile(recs)
	found := map[string]bool{}
	var all []string
	for _, r := range recs[:n] {
		fr := runtime.CallersFrames(r.Stack())
		for {
			f, more := fr.Next()
			all = append(all, fmt.Sprintf("%s:%d", f.Function, f.Line))
			if f.Function == "main.a" && f.Line == la+1 {
				found["a"] = true
			}
			if f.Function == "main.b" && f.Line == lb+1 {
				found["b"] = true
			}
			if !more {
				break
			}
		}
	}
	fmt.Println("profile a", found["a"], "b", found["b"])
	if bad || !found["a"] || !found["b"] {
		fmt.Println("block profile frames:", strings.Join(all, " "))
		os.Exit(1)
	}
}
