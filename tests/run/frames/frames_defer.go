// Frames of deferred calls: a deferred closure at a normal return, a
// deferred method (gc's deferwrap), a deferred call while a panic unwinds,
// and the frames of the panicking function seen from the recovering defer.
// The golden is gc's output.
package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
)

type T struct{}

func (T) M(s string) { probe(s) }

func atReturn() {
	defer func() { probe("defer at return") }()
	fmt.Println("body")
}

func deferMethod() {
	var t T
	defer t.M("deferred method")
}

func boom() { panic("boom") }

func recovers() {
	defer func() {
		if r := recover(); r != nil {
			probe("recovering defer")
		}
	}()
	boom()
}

func unwinding() {
	defer func() { _ = recover() }()
	func() {
		defer func() { probe("defer while unwinding") }()
		boom()
	}()
}

func main() {
	atReturn()
	deferMethod()
	recovers()
	unwinding()
}

// The probe prints what code sees of its callers through the APIs whose
// results do not depend on inlining (gc expands inlined frames in all of
// them): runtime.Callers with CallersFrames, runtime.Caller with
// FuncForPC, and debug.Stack. Frames of package runtime other than
// runtime.main and runtime.goexit, and of runtime/debug, are left out:
// the corpus checks the frames of the program.
func probe(tag string) {
	fmt.Println("==", tag)
	for _, l := range frames() {
		fmt.Println("  F", l)
	}
	fmt.Println("  C1", caller(2))
	fmt.Println("  C2", caller(3))
	for _, l := range stack() {
		fmt.Println("  S", l)
	}
}

func keep(fn string) bool {
	if strings.HasPrefix(fn, "runtime.") {
		return fn == "runtime.main" || fn == "runtime.goexit"
	}
	return !strings.HasPrefix(fn, "runtime/debug.") && fn != "main.probe" && fn != "main.frames" && fn != "main.stack" && fn != "panic"
}

// where names a frame: function, file base name and line. The runtime's own
// frames have gc's runtime source positions, so only their names count.
func where(fn, file string, line int) string {
	if strings.HasPrefix(fn, "runtime.") {
		return fn
	}
	return fmt.Sprintf("%s %s:%d", fn, filepath.Base(file), line)
}

func frames() []string {
	pcs := make([]uintptr, 64)
	n := runtime.Callers(1, pcs)
	fr := runtime.CallersFrames(pcs[:n])
	var out []string
	for {
		f, more := fr.Next()
		if keep(f.Function) {
			out = append(out, where(f.Function, f.File, f.Line))
		}
		if !more {
			break
		}
	}
	return out
}

func caller(skip int) string {
	pc, file, line, ok := runtime.Caller(skip)
	name := "?"
	if f := runtime.FuncForPC(pc); f != nil {
		name = f.Name()
	}
	return fmt.Sprint(ok, " ", where(name, file, line))
}

// stack parses debug.Stack: a function line (arguments dropped) and its
// file:line (offset dropped), or "created by F".
func stack() []string {
	lines := strings.Split(string(debug.Stack()), "\n")
	var out []string
	for i := 1; i < len(lines); i++ {
		l := lines[i]
		if l == "" || strings.HasPrefix(l, "\t") {
			continue
		}
		fn := l
		if strings.HasPrefix(l, "created by ") {
			fn = strings.TrimPrefix(l, "created by ")
			if j := strings.Index(fn, " in goroutine"); j >= 0 {
				fn = fn[:j]
			}
		} else if j := strings.LastIndex(l, "("); j > 0 {
			fn = l[:j]
		}
		at := ""
		if i+1 < len(lines) && strings.HasPrefix(lines[i+1], "\t") {
			at = strings.TrimPrefix(lines[i+1], "\t")
			if j := strings.Index(at, " +0x"); j >= 0 {
				at = at[:j]
			}
		}
		if !keep(fn) {
			continue
		}
		file, line := at, 0
		if j := strings.LastIndex(at, ":"); j >= 0 {
			file = at[:j]
			fmt.Sscan(at[j+1:], &line)
		}
		w := where(fn, file, line)
		if strings.HasPrefix(l, "created by ") {
			w = "created by " + w
		}
		out = append(out, w)
	}
	return out
}
