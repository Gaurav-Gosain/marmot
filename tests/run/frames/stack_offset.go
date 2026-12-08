package main

// runtime.Stack and debug.Stack print each frame's position as gc does,
// "file:line +0xOFF", and the line of a nil dereference is the line of the
// load (Go issue 27201 looks for "issue27201.go:20 ").

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

var sink int64

func f(p *int32) {
	defer check()
	v := *p // line 18
	sink = int64(v)
}

func check() {
	_ = recover()
	var buf [4096]byte
	s := string(buf[:runtime.Stack(buf[:], false)])
	fmt.Println("runtime.Stack line 18:", strings.Contains(s, "stack_offset.go:18 +0x"))
	fmt.Println("runtime.Stack line 19:", strings.Contains(s, "stack_offset.go:19 "))
	d := string(debug.Stack())
	fmt.Println("debug.Stack line 18:", strings.Contains(d, "stack_offset.go:18 +0x"))
}

func main() {
	f(nil)
}
