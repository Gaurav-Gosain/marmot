package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestInstancePartShared(t *testing.T) {
	if testing.Short() || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("builds x86-64 ELF executables")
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
	t.Setenv("MARMOT_USER_PART", "1")
	t.Setenv("MARMOT_INSTANCE_PART", "1")
	t.Setenv("MARMOT_TIER0", "1")
	t.Setenv("MARMOT_INCREMENTAL", "1")
	t.Setenv("MARMOT_PART_INSTRS", "40000")
	t.Setenv("MARMOT_CHECK_ESC_TAGS", "1")
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("GOWORK", "off")
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	run := func(dir, want string) string {
		t.Helper()
		var log bytes.Buffer
		exe := filepath.Join(root, "prog")
		cfg := Config{Root: root, Dir: filepath.Join(src, dir), Output: exe, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm", Patterns: []string{"."}, Stderr: &log, Verbose: true, Work: true}
		if _, err := Build(cfg); err != nil {
			t.Fatalf("%v\n%s", err, log.String())
		}
		if out, err := exec.Command(exe).CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != want {
			t.Fatalf("want %s: %v\n%s", want, err, out)
		}
		return log.String()
	}
	// The generic's private string goes through the LLVM fallback. Two
	// copies of the same object would define the same hidden symbol twice.
	const mod = "github.com/Gaurav-Gosain/marmot"
	write("both/go.mod", "module "+mod+"\n\ngo 1.24\n")
	write("both/cpu/cpu.go", "package cpu\nfunc Prefetch(addr uintptr, rw, locality int) {}\n")
	write("both/g/g.go", `package g
import "github.com/Gaurav-Gosain/marmot/cpu"
//go:noinline
func Word[T any](x T) string {
	cpu.Prefetch(0, 0, 3)
	return "shared"
}
`)
	for _, name := range []string{"a", "b"} {
		write("both/"+name+"/pkg.go", "package "+name+"\n"+`import "github.com/Gaurav-Gosain/marmot/g"
func Word() string { return g.Word(42) }
`)
	}
	write("both/main.go", `package main
import ("github.com/Gaurav-Gosain/marmot/a"; "github.com/Gaurav-Gosain/marmot/b")
func main() {println(a.Word(),b.Word())}
`)
	for _, batch := range []string{"1", ""} {
		t.Setenv("MARMOT_NO_STREAM", batch)
		t.Setenv("MARMOT_TIER1", "0")
		if log := run("both", "shared shared"); strings.Count(log, ": separate module") != 2 {
			t.Fatalf("did not split both packages\n%s", log)
		}
		run("both", "shared shared")
		t.Setenv("MARMOT_TIER1", "sync")
		run("both", "shared shared")
		if log := run("both", "shared shared"); !strings.Contains(log, "compiled 0 of ") || strings.Contains(log, " 0 tier 1 objects") {
			t.Fatalf("missed the optimized pair\n%s", log)
		}
	}
}
