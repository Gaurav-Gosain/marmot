package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
)

func TestInstancePartCache(t *testing.T) {
	root := t.TempDir()
	save := func(pkg, body string) string {
		t.Helper()
		b := build{cfg: Config{Root: root, Emit: "exe"}, work: t.TempDir()}
		main := codegen.Module{Text: new(codegen.Text)}
		main.Text.Prepend("module {}\n")
		parts := []codegen.Module{{Text: new(codegen.Text), InstancePart: true}}
		parts[0].Text.Prepend(body)
		if err := b.spillParts(0, &main, parts, true, new(atomic.Bool), []string{pkg}, 1); err != nil {
			t.Fatal(err)
		}
		paths, _, key, ok := b.cachedParts(pkg)
		if !ok || key == "" || key != main.InstanceKey || len(paths) != 2 || b.partKeys[0] != "" || parts[0].Text != nil {
			t.Fatalf("incorrect instance part for %s: %v %v", pkg, paths, b.partKeys)
		}
		if len(b.partIDs) != 1 || b.partIDs[0] != (partID{0, 1}) {
			t.Fatalf("unexpected link order for the instance part: %v", b.partIDs)
		}
		if got := b.moduleJobKey(0, pkg, &main); got != b.textKey(0, pkg)+"+"+key {
			t.Fatalf("missing import key: %q", got)
		}
		return paths[1]
	}
	// Repeated types exercise the writer's alias substitution.
	body := "module { llvm.func @a(" + strings.Repeat("!llvm.struct<(i64, i64)>, ", 4) + "i64) }\n"
	path := save("one", body)
	if save("two", body) != path {
		t.Fatal("the package key changed the instance path")
	}
	old := save("three", "module { llvm.func @changed() }\n")
	if old == path {
		t.Fatal("different modules share an entry")
	}
	b := build{cfg: Config{Root: root}}
	for _, damage := range []string{"missing", "truncated", "wrong with matching check"} {
		switch damage {
		case "missing":
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		case "truncated":
			if err := os.Truncate(path, 1); err != nil {
				t.Fatal(err)
			}
		default:
			for _, ext := range []string{"", ".ck"} {
				data, err := os.ReadFile(old + ext)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path+ext, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, _, _, ok := b.cachedParts("one"); ok {
			t.Fatalf("accepted a %s instance part", damage)
		}
		save("one", body)
	}
}

// TestInstancePartEdit exercises the driver, object cache and background
// compiler together. -work bypasses the executable cache on unchanged builds.
// Set MARMOT_STACKMAPS=1 and MARMOT_STACKMAPS_LLVM=1 in the test
// environment to exercise both tiers with stack maps.
func TestInstancePartEdit(t *testing.T) {
	if testing.Short() || runtime.GOARCH != "amd64" {
		t.Skip("builds x86-64 executables")
	}
	inst := os.Getenv("MARMOT_ROOT")
	if inst == "" {
		inst, _ = filepath.Abs("../..")
	}
	if _, err := os.Stat(filepath.Join(inst, "build/bin/marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	root, src := t.TempDir(), t.TempDir()
	for _, name := range []string{"lib", "build/bin", "build/lib"} {
		dst := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(inst, name), dst); err != nil {
			t.Fatal(err)
		}
	}
	// A file that ages out of fileSigRacy's window during the test
	// changes its key once without an edit. Give each edit a distinct
	// timestamp outside that window before measuring cache hits.
	stamp := time.Now().Add(-time.Hour)
	write := func(name, content string) {
		t.Helper()
		file := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		stamp = stamp.Add(time.Second)
		if err := os.Chtimes(file, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/edit\n\ngo 1.24\n")
	write("g/g.go", `package g
import "runtime"

//go:noinline
func Pick[T any](a []T, less func(T,T) bool) T {
	runtime.GC()
	if less(a[0], a[1]) { return a[0] }
	return a[1]
}

//go:noinline
func Fault[T any](a []T) T {
	return a[2]
}

//go:noinline
func ID[T any](x T) T { return x }
`)
	write("other/other.go", `package other
import "example.com/edit/g"
func Value() int { return g.ID(17) }
`)
	const program = `package main
import (
	"example.com/edit/g"
	"example.com/edit/other"
	"runtime"
	"strings"
)
type record struct { key int; FIELDS }
//go:noinline
func less(a, b record) bool {
	pc := make([]uintptr, 32)
	fs := runtime.CallersFrames(pc[:runtime.Callers(1, pc)])
	for {
		f, more := fs.Next()
		if strings.Contains(f.Function, "g.Pick") { break }
		if !more { panic("missing generic frame") }
	}
	return a.key < b.key
}
func probe() (ok bool) {
	defer func() { ok = recover() != nil }()
	g.Fault([]int{1})
	return
}
func catcher() {
	if recover() != "caught" { panic("bad recover") }
}
//go:noinline
func runCatch(f func()) {
	defer f()
	panic("caught")
}
func main() {
	runCatch(catcher)
	x := 23
	_ = x
	a := []record{{key: 4, INIT}, {key: 7, INIT}}
	r := g.Pick(a, less)
	CHECK
	if g.ID(17) != other.Value() || !probe() { panic("bad result") }
	EXTRA
	println(r.key)
}
`
	t.Setenv("MARMOT_INSTANCE_PART", "")
	if err := os.Unsetenv("MARMOT_INSTANCE_PART"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARMOT_USER_PART", "0")
	t.Setenv("MARMOT_TIER0", "1")
	t.Setenv("MARMOT_TIER1", "sync")
	t.Setenv("MARMOT_INCREMENTAL", "1")
	t.Setenv("MARMOT_PART_INSTRS", "40000")
	t.Setenv("MARMOT_CHECK_ESC_TAGS", "1")
	t.Setenv("MARMOT_OUTPUT", "plain")
	t.Setenv("TMPDIR", t.TempDir())
	exe := filepath.Join(root, "prog")
	pattern := "."
	trim := false
	buildRun := func(code, want string, fault bool) string {
		t.Helper()
		if old, err := os.ReadFile(filepath.Join(src, "main.go")); err != nil || string(old) != code {
			write("main.go", code)
		}
		var log bytes.Buffer
		cfg := Config{Root: root, Dir: src, Output: exe, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
			Patterns: []string{pattern}, Stderr: &log, Verbose: true, Work: true, TrimPath: trim}
		if _, err := Build(cfg); err != nil {
			t.Fatalf("%v\n%s", err, log.String())
		}
		out, err := exec.Command(exe).CombinedOutput()
		if fault {
			if want == "" {
				want = "g.go:13"
			}
			if err == nil || !bytes.Contains(out, []byte(want)) {
				t.Fatalf("missing fault line: %v\n%s", err, out)
			}
		} else if err != nil || strings.TrimSpace(string(out)) != want {
			t.Fatalf("want %s: %v\n%s", want, err, out)
		}
		return log.String()
	}
	parts := func() []string {
		list, err := filepath.Glob(filepath.Join(root, "build/cache/mlir/instances-*.mlir"))
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	var code string
	for i, edit := range []struct {
		fields, init, check, extra, op, want string
		count                                int
	}{
		{"", "", "", "", "<", "4", 1},
		{"", "", "", "", ">", "7", 1},
		{"padding [4]int", "", "", "", ">", "7", 2},
		{"p *int", "p: &x", "runtime.GC(); if *r.p != 23 { panic(23) }", "", ">", "7", 3},
		{"p *int", "p: &x", "runtime.GC(); if *r.p != 23 { panic(23) }", "if g.ID(true) != true { panic(1) }", ">", "7", 4},
	} {
		code = strings.NewReplacer("FIELDS", edit.fields, "INIT", edit.init, "CHECK", edit.check, "EXTRA", edit.extra, " < ", " "+edit.op+" ").Replace(program)
		log := buildRun(code, edit.want, false)
		if got := len(parts()); got != edit.count {
			t.Fatalf("edit %d: %d parts, want %d\n%s", i, got, edit.count, log)
		}
		if i == 0 {
			extra, err := os.ReadFile(parts()[0])
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(extra, []byte("llvm.func linkonce_odr @main.less$fv(")) ||
				bytes.Contains(extra, []byte("main.less$fv.c")) || bytes.Contains(extra, []byte("main.catcher$fv")) {
				t.Fatal("the instance part must contain only the simple adapter and no closure object")
			}
		}
		if i == 1 && !strings.Contains(log, "compiled 1 of ") {
			t.Fatalf("the comparator edit recompiled the instances\n%s", log)
		}
	}
	log := buildRun(code, "7", false)
	if !strings.Contains(log, "compiled 0 of ") || strings.Contains(log, "instance part:") {
		t.Fatalf("the unchanged build missed the cache\n%s", log)
	}
	for _, path := range parts() {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	buildRun(code, "7", false)
	buildRun(strings.Replace(code, "println(r.key)", "g.Fault([]int{1})", 1), "", true)
	// The batch path uses modKeys instead of the streamed job list.
	t.Setenv("MARMOT_NO_STREAM", "1")
	buildRun(code, "7", false)
	if log := buildRun(code, "7", false); !strings.Contains(log, "compiled 0 of ") {
		t.Fatalf("the batch build missed the optimized part\n%s", log)
	}
	// Without an imported instance the adapter must stay in the only module.
	buildRun(`package main
func inc(i int) int { return i+1 }
//go:noinline
func apply(f func(int) int) int { return f(6) }
func main() { println(apply(inc)) }
`, "7", false)

	// The same source split above as a package. A named file has no
	// package key, so the worker needs both bodies in the same module.
	pattern = "main.go"
	if log := buildRun(code, "7", false); strings.Contains(log, "instance part:") {
		t.Fatalf("attempted an unpaired split for a named file\n%s", log)
	}
	if log := buildRun(code, "7", false); !strings.Contains(log, "compiled 0 of ") {
		t.Fatalf("the named file missed the optimized object\n%s", log)
	}

	// Main and its imported library both own a stable part. An edit to
	// either entry point should reuse both. Moving a captured pointer
	// through a callback also exercises the stack maps of the second part.
	t.Setenv("MARMOT_NO_STREAM", "")
	t.Setenv("MARMOT_USER_PART", "1")
	pattern = "."
	const entry = `package main
import "example.com/edit/lib"
//go:noinline
func check(x int) int { return x*2 }
func main() { println(check(lib.Run(3))) }
`
	const lib = `package lib
var bias = 1
func Run(x int) int {
	p := &x
	return apply(func() int { return odd(*p) }) + bias
}
func odd(x int) int {
	if x == 0 { return 0 }
	return even(x-1)+1
}
`
	const helper = `package lib
import "runtime"
//go:noinline
func apply(f func() int) int { runtime.GC(); return f() }
func even(x int) int {
	if x == 0 { return 0 }
	return odd(x-1)+1
}
`
	write("lib/run.go", lib)
	write("lib/helper.go", helper)
	before := len(parts())
	check := func(code, want string, extra int) {
		t.Helper()
		log := buildRun(code, want, false)
		if got := len(parts()) - before; got != extra {
			t.Fatalf("got %d new stable parts, want %d\n%s", got, extra, log)
		}
	}
	check(entry, "8", 2)
	edited := strings.Replace(entry, "Run(3)", "Run(4)", 1)
	check(edited, "10", 2)
	write("lib/run.go", strings.Replace(lib, "+ bias", "+ bias + 1", 1))
	check(edited, "12", 2)
	write("lib/helper.go", strings.Replace(helper, "+1", "+3", 1))
	check(edited, "20", 3)
	check(edited, "20", 3)
	write("lib/run.go", strings.NewReplacer("p := &x", "p := struct{ pad [3]int; val *int }{val: &x}", "odd(*p)", "odd(*p.val)").Replace(lib))
	check(edited, "18", 4)
	check(edited, "18", 4)
	buildRun(code, "7", false)
	buildRun(strings.Replace(code, "println(r.key)", "g.Fault([]int{1})", 1), "", true)

	if runtime.GOOS != "linux" {
		return
	}
	trim = true
	t.Setenv("MARMOT_DWARF", "raw")
	const probe = `package main
import "runtime"
func main() {
	probe(false)
}
//go:noinline
func probe(fail bool) {
	_, file, line, _ := runtime.Caller(0)
	println(file, line)
	if fail { panic("fault") }
}
`
	before = len(parts())
	check(probe, "example.com/edit/main.go 8", 1)
	checkUserDWARF(t, exe, "example.com/edit/main.go", 8)
	check("\n"+probe, "example.com/edit/main.go 9", 1)
	shifted := strings.Replace("\n"+probe, "probe(false)", "\n	probe(false)", 1)
	check(shifted, "example.com/edit/main.go 10", 1)
	check(shifted, "example.com/edit/main.go 10", 1)
	checkUserDWARF(t, exe, "example.com/edit/main.go", 10)
	buildRun(strings.Replace(shifted, "probe(false)", "probe(true)", 1), "example.com/edit/main.go:12", true)
	if got := len(parts()) - before; got != 1 {
		t.Fatalf("a line shift created %d parts", got)
	}
}

func TestInstancePartLimits(t *testing.T) {
	t.Setenv("MARMOT_TIER0", "1")
	t.Setenv("MARMOT_PART_INSTRS", "40000")
	t.Setenv("MARMOT_INSTANCE_PART", "")
	if err := os.Unsetenv("MARMOT_INSTANCE_PART"); err != nil {
		t.Fatal(err)
	}
	b := build{goarch: "amd64", incr: true, cfg: Config{Emit: "exe", Dialect: "llvm"}}
	if !b.instancePart() {
		t.Fatal("the default did not enable the instance part")
	}
	for _, change := range []func(*build){
		func(b *build) { b.goarch = "arm64" },
		func(b *build) { b.cfg.Emit = "obj" },
		func(b *build) { b.cfg.GPU = "cuda" },
		func(b *build) { b.cfg.Dialect = "go" },
		func(b *build) { b.cfg.Release = true },
		func(b *build) { b.cfg.OptSet = true },
		func(b *build) { b.cfg.Race = true },
		func(b *build) { b.incr = false },
	} {
		other := build{goarch: b.goarch, incr: true, cfg: b.cfg}
		change(&other)
		if other.instancePart() {
			t.Fatal("enabled a split outside x86-64 development executables")
		}
	}
	for _, value := range []string{"", "0", "1", "1extra"} {
		t.Setenv("MARMOT_INSTANCE_PART", value)
		if b.instancePart() != (value != "0") {
			t.Fatalf("unexpected instance part setting with %q", value)
		}
	}
	t.Setenv("MARMOT_TIER0", "0")
	if b.instancePart() {
		t.Fatal("enabled the instance part outside tier 0")
	}
}
