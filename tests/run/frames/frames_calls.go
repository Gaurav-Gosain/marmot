// Frames of calls: plain, a small leaf, methods (pointer and value
// receivers, through an interface, promoted from an embedded field, method
// values and expressions), closures, generics, recursion, init functions and
// a package variable's initializer. Each probe prints the frames that
// runtime.Callers, runtime.Caller with FuncForPC and debug.Stack give; the
// golden is gc's output, so every build mode must give the same frames.
package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
)

type T struct{ n int }

func (t *T) Ptr()  { probe("pointer receiver") }
func (t T) Val()   { probe("value receiver") }
func (t *T) Leaf() { probe("pointer receiver leaf") }

type I interface{ Ptr() }

type Outer struct{ *T }

type Box[E any] struct{ v E }

func (b *Box[E]) Get() E {
	probe("generic method")
	return b.v
}

func G[E any](e E) E {
	probe("generic function")
	return e
}

// nest's closures run through call, which gc does not inline, so gc names
// them main.nest.func1 and main.nest.func1.1. A closure that gc inlines into
// its caller is named for the caller (main.nest.func1.func1, Go issue
// 60324): its name depends on gc's inliner, which no other compiler follows.
//
//go:noinline
func nest() {
	call(func() {
		probe("closure")
		call(func() { probe("nested closure") })
	})
}

//go:noinline
func call(f func()) { f() }

func a() { b() }
func b() { probe("plain") }

func leaf() { probe("leaf") }

func rec(n int) {
	if n == 0 {
		probe("recursion")
		return
	}
	rec(n - 1)
}

var initVar = func() int {
	probe("package variable initializer")
	return 1
}()

func init() { probe("init") }

func main() {
	a()
	for i := 0; i < 1; i++ {
		leaf()
	}
	t := &T{1}
	t.Ptr()
	t.Val()
	t.Leaf()
	var i I = t
	i.Ptr()
	o := Outer{t}
	o.Ptr()
	f := t.Ptr
	f()
	g := (*T).Ptr
	g(t)
	h := T.Val
	h(*t)
	nest()
	_ = G(3)
	_ = G("s")
	_ = (&Box[int]{4}).Get()
	rec(2)
	_ = initVar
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