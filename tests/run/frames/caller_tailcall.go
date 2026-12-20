// runtime.Caller and runtime.Callers must see every frame that go run sees. A call in tail
// position (self, sibling or mutual recursion) keeps its frame. MARMOT_KEEP_RECURSION=0 lets
// -release and -O 2 turn self recursion into a loop, and this program then fails.
package main

import (
	"fmt"
	"runtime"
)

func callerLine(skip int) int {
	_, _, l, _ := runtime.Caller(skip + 1)
	return l
}

//go:noinline
func selfTail(n int) int {
	if n == 0 {
		return callerLine(1) // the line of the selfTail call that made this one
	}
	return selfTail(n - 1)
}

//go:noinline
func selfNonTail(n int) int {
	if n == 0 {
		return callerLine(1)
	}
	return selfNonTail(n-1) + n // an add after the call: an accumulator, not a tail call
}

//go:noinline
func leaf() int { return callerLine(1) }

//go:noinline
func siblingTail() int {
	return leaf()
}

//go:noinline
func ping(n int) int {
	if n == 0 {
		return callerLine(1)
	}
	return pong(n - 1)
}

//go:noinline
func pong(n int) int {
	return ping(n)
}

//go:noinline
func depthTail(n int) int {
	if n == 0 {
		pc := make([]uintptr, 64)
		k := runtime.Callers(1, pc)
		frames := runtime.CallersFrames(pc[:k])
		d := 0
		for {
			f, more := frames.Next()
			if f.Function == "main.depthTail" {
				d++
			}
			if !more {
				break
			}
		}
		return d
	}
	return depthTail(n - 1)
}

func main() {
	fmt.Println("selfTail", selfTail(3))
	fmt.Println("selfNonTail", selfNonTail(3)-6)
	fmt.Println("siblingTail", siblingTail())
	fmt.Println("ping", ping(2))
	fmt.Println("depthTail", depthTail(4))
}
