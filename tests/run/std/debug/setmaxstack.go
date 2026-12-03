// runtime/debug.SetMaxStack: a goroutine that recurses past the limit
// stops with gc's stack overflow report for that limit. Before, marmot kept
// the value and never read it: the recursion ran to marmot's 64 MiB
// reservation. The goroutine starts after the call (marmot applies the
// limit to goroutines started later; gc to every goroutine).
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
)

var sink int

// touch keeps pad in the frame of deep, and the call after the recursive
// one keeps the compiler from turning the recursion into a loop.
//
//go:noinline
func touch(p *[256]byte, n int) int {
	p[n%256]++
	return int(p[n%256])
}

//go:noinline
func deep(n int) int {
	var pad [256]byte
	if n == 0 {
		return touch(&pad, n)
	}
	r := deep(n - 1)
	return r + touch(&pad, n)
}

func main() {
	if os.Getenv("MAXSTACK_CHILD") == "1" {
		fmt.Println("old limit:", debug.SetMaxStack(1<<20))
		done := make(chan int)
		go func() { done <- deep(1 << 17) }() // over 1 MiB with any frame size
		sink = <-done
		fmt.Println("no overflow")
		return
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "MAXSTACK_CHILD=1")
	out, err := cmd.CombinedOutput()
	s := string(out)
	code := -1
	if e, ok := err.(*exec.ExitError); ok {
		code = e.ExitCode()
	}
	fmt.Println("exit status 2:", code == 2)
	fmt.Println("old limit 1000000000:", strings.Contains(s, "old limit: 1000000000"))
	fmt.Println("limit line:", strings.Contains(s, "goroutine stack exceeds 1048576-byte limit"))
	fmt.Println("fatal error:", strings.Contains(s, "fatal error: stack overflow"))
}
