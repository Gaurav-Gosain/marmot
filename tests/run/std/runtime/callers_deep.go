// The frames of a 200-deep recursion, from runtime.Callers and from
// runtime.Stack, as gc gives them: every frame, past any fixed buffer of the
// walk. The output does not depend on paths or addresses.
// tests/wasm/deepcallers runs it on wasm with the host stack imports.
package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

const depth = 200

//go:noinline
func rec(n int) int {
	if n == 0 {
		report()
		return 0
	}
	return rec(n-1)*3 + n // not a tail call: every level keeps its frame
}

func report() {
	pcs := make([]uintptr, 1024)
	n := runtime.Callers(1, pcs)
	fmt.Println("callers:")
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		if strings.HasPrefix(f.Function, "main.") {
			fmt.Printf("  %s %s:%d\n", f.Function, filepath.Base(f.File), f.Line)
		}
		if !more {
			break
		}
	}
	buf := make([]byte, 1<<20)
	s := string(buf[:runtime.Stack(buf, false)])
	fmt.Println("stack:")
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "main.") {
			fmt.Println(" ", line[:strings.LastIndexByte(line, '(')])
		} else if strings.HasPrefix(line, "\t") && strings.Contains(line, "callers_deep.go:") {
			l := line[strings.LastIndex(line, "callers_deep.go:"):]
			if i := strings.IndexByte(l, ' '); i >= 0 {
				l = l[:i]
			}
			fmt.Println("   ", l)
		} else if strings.Contains(line, "frames elided") {
			fmt.Println(" ", strings.TrimSpace(line))
		}
	}
}

func main() {
	rec(depth)
}
