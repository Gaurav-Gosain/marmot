package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// TestSharedHelpersAgree checks the copies of shared functions (generic
// instances, wrappers: linkonce_odr) in the modules of a build. Every module
// that uses a shared function emits its own copy, and the linker or the
// whole-program pass keeps one of them. So a copy must not refer to an
// internal function of its own module: another module's copy of the same
// function names a different one, and the copy that is kept can be left with
// an undefined helper. Open defer runners and defer thunks were internal and
// numbered by a module-wide counter (grpc -release:
// buffer.(*Unbounded[T]).Close[interface{}]$opendefer4 undefined). The
// program has generic methods with open defers and with stack defers (a
// defer in a loop), instantiated with interface{}, a named type of each
// package and a type of the generic package, in two packages. It checks the
// MLIR of every module in dev and -release, and runs both binaries.
func TestSharedHelpersAgree(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("native host only")
	}
	if testing.Short() {
		t.Skip("builds a program")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	src := filepath.Join(t.TempDir(), "prog")
	files := map[string]string{
		"go.mod": "module example.com/sharedhelp\n\ngo 1.24\n",
		"buf/buf.go": `package buf

import "sync"

type Item struct{ N int }

type Unbounded[T any] struct {
	mu      sync.Mutex
	backlog []T
	closed  bool
	c       chan T
}

func New[T any]() *Unbounded[T] { return &Unbounded[T]{c: make(chan T, 1)} }

func (b *Unbounded[T]) Put(t T) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	if len(b.backlog) == 0 {
		select {
		case b.c <- t:
			return
		default:
		}
	}
	b.backlog = append(b.backlog, t)
}

func (b *Unbounded[T]) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	if len(b.backlog) == 0 {
		close(b.c)
	}
}

// Drain has a defer in a loop: a stack defer, run by a thunk.
func (b *Unbounded[T]) Drain(f func(T)) (n int) {
	for _, x := range b.backlog {
		defer func() { f(x); n++ }()
	}
	return 0
}

func (b *Unbounded[T]) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.backlog)
}
`,
		"a/a.go": `package a

import "example.com/sharedhelp/buf"

type Name string

func Run() int {
	x := buf.New[any]()
	y := buf.New[Name]()
	z := buf.New[buf.Item]()
	for i := 0; i < 3; i++ {
		x.Put(i)
		y.Put(Name("a"))
		z.Put(buf.Item{N: i})
	}
	s := 0
	n := x.Drain(func(v any) { s += v.(int) }) + y.Drain(func(Name) { s++ }) + z.Drain(func(it buf.Item) { s += it.N })
	x.Close()
	y.Close()
	z.Close()
	return s*100 + n*10 + x.Len()
}
`,
		"b/b.go": `package b

import "example.com/sharedhelp/buf"

type Count int

func Run() int {
	x := buf.New[any]()
	y := buf.New[Count]()
	z := buf.New[buf.Item]()
	for i := 0; i < 4; i++ {
		x.Put("s")
		y.Put(Count(i))
		z.Put(buf.Item{N: 2 * i})
	}
	s := 0
	n := x.Drain(func(v any) { s += len(v.(string)) }) + y.Drain(func(c Count) { s += int(c) }) + z.Drain(func(it buf.Item) { s += it.N })
	x.Close()
	y.Close()
	z.Close()
	return s*100 + n*10 + y.Len()
}
`,
		"main.go": `package main

import (
	"fmt"

	"example.com/sharedhelp/a"
	"example.com/sharedhelp/b"
)

func main() { fmt.Println(a.Run(), b.Run()) }
`,
	}
	for name, text := range files {
		p := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The first Put of each queue goes to the channel, the rest to the
	// backlog. a: s = 1+2 + 2 + 1+2 = 8, n = 6 (the deferred calls run after
	// return 0), Len 2. b: s = 3 + 1+2+3 + 2+4+6 = 21, n = 9, Len 3. The job
	// that adds this test checks the line against gc.
	const want = "862 2193\n"
	if goBin, err := exec.LookPath("go"); err == nil {
		cmd := exec.Command(goBin, "run", ".")
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "CGO_ENABLED=0")
		if got, err := cmd.Output(); err != nil || string(got) != want {
			t.Fatalf("gc: output %q (%v), want %q", got, err, want)
		}
	}
	for _, mode := range []string{"dev", "release"} {
		t.Run(mode, func(t *testing.T) {
			tmp := t.TempDir() // the work directory goes here (-work keeps it)
			t.Setenv("TMPDIR", tmp)
			out := filepath.Join(src, "p-"+mode)
			cfg := Config{Root: root, Dir: src, Output: out, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
				Patterns: []string{"."}, Stderr: os.Stderr, Work: true, NoCache: true}
			if mode == "release" {
				cfg.OptLevel, cfg.Dialect, cfg.Release = "3", "go", true
			}
			if _, err := Build(cfg); err != nil {
				t.Fatal(err)
			}
			mods, _ := filepath.Glob(filepath.Join(tmp, "marmot-*", "m*.mlir"))
			if len(mods) < 3 {
				t.Fatalf("%d module files in the work directory, want one per package", len(mods))
			}
			shared := 0
			// A linkonce_odr helper must have one body: the linker keeps any
			// copy. first maps a helper to the first module with it.
			type copy1 struct{ mod, body string }
			first := map[string]copy1{}
			helpers, compared := 0, 0
			for _, m := range mods {
				data, err := os.ReadFile(m)
				if err != nil {
					t.Fatal(err)
				}
				n, bad, bodies := sharedRefsLocal(string(data))
				shared += n
				for _, b := range bad {
					t.Errorf("%s: %s", filepath.Base(m), b)
				}
				for name, body := range bodies {
					if !helperName.MatchString(name) {
						continue
					}
					helpers++
					c, ok := first[name]
					if !ok {
						first[name] = copy1{filepath.Base(m), body}
						continue
					}
					compared++
					if c.body != body {
						t.Errorf("linkonce_odr helper %s differs between %s and %s:\n%s\n----\n%s", name, c.mod, filepath.Base(m), c.body, body)
					}
				}
			}
			if shared == 0 {
				t.Fatal("no linkonce_odr function in any module: the check covers nothing")
			}
			t.Logf("%d modules, %d linkonce_odr functions, %d linkonce_odr helpers, %d compared with a copy in another module", len(mods), shared, helpers, compared)
			// In dev, packages a and b both emit the instances of buf (with -release
			// large instances live in one module, home.go).
			if mode == "dev" && compared == 0 && !t.Failed() {
				t.Error("no linkonce_odr helper is in two modules: the body check covers nothing")
			}
			got, err := exec.Command(out).Output()
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != want {
				t.Errorf("output %q, want %q", got, want)
			}
		})
	}
}

var (
	funcHead   = regexp.MustCompile(`^  llvm\.func (internal |linkonce_odr |private |weak |weak_odr |external )?(@"[^"]*"|@[^\s(]+)\(`)
	locRef     = regexp.MustCompile(` loc\(#loc[0-9]+\)`)
	helperName = regexp.MustCompile(`\$(opendefer|thunk)[0-9]+"?$`)
	symRef     = regexp.MustCompile(`@"[^"]*"|@[A-Za-z0-9_.$\-]+`)
)

// sharedRefsLocal returns the number of linkonce_odr functions in one
// module's MLIR text, each reference from one of them to an internal
// function of the module, and their bodies without location references
// (#locN aliases are numbered per module).
func sharedRefsLocal(text string) (int, []string, map[string]string) {
	internal := map[string]bool{}
	type body struct {
		name  string
		lines []string
	}
	var shared []body
	var cur *body
	for _, l := range strings.Split(text, "\n") {
		if m := funcHead.FindStringSubmatch(l); m != nil {
			cur = nil
			switch m[1] {
			case "internal ", "private ":
				internal[m[2]] = true
			case "linkonce_odr ":
				shared = append(shared, body{name: m[2]})
				cur = &shared[len(shared)-1]
			}
			continue
		}
		if l == "  }" {
			cur = nil
			continue
		}
		if cur != nil {
			cur.lines = append(cur.lines, l)
		}
	}
	var bad []string
	for _, b := range shared {
		seen := map[string]bool{}
		for _, l := range b.lines {
			for _, r := range symRef.FindAllString(l, -1) {
				if internal[r] && !seen[r] {
					seen[r] = true
					bad = append(bad, "linkonce_odr "+b.name+" refers to internal "+r)
				}
			}
		}
	}
	bodies := map[string]string{}
	for _, b := range shared {
		bodies[b.name] = locRef.ReplaceAllString(strings.Join(b.lines, "\n"), "")
	}
	return len(shared), bad, bodies
}
