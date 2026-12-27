package driver

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

func instanceFixture(t *testing.T) (string, string, func(string, string), func(string, string) (*build, string)) {
	t.Helper()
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
	privateRoot(t, inst, root)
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
	run := func(dir, want string) (*build, string) {
		t.Helper()
		var log bytes.Buffer
		exe := filepath.Join(root, "prog")
		cfg := Config{Root: root, Dir: filepath.Join(src, dir), Output: exe, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm", Patterns: []string{"."}, Stderr: &log, Verbose: true, Work: true}
		cfg.Target = ResolveTarget(cfg.Target)
		b, err := build1(cfg)
		if err != nil {
			t.Fatalf("%v\n%s", err, log.String())
		}
		if out, err := exec.Command(exe).CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != want {
			t.Fatalf("want %s: %v\n%s", want, err, out)
		}
		return b, log.String()
	}
	return root, src, write, run
}

func TestInstancePartShared(t *testing.T) {
	for _, batch := range []bool{false, true} {
		for _, mixed := range []bool{false, true} {
			t.Run(fmt.Sprintf("batch=%t/mixed=%t", batch, mixed), func(t *testing.T) {
				t.Setenv("MARMOT_NO_STREAM", "")
				if batch {
					t.Setenv("MARMOT_NO_STREAM", "1")
				}
				testInstancePartShared(t, mixed)
			})
		}
	}
}

func testInstancePartShared(t *testing.T, mixed bool) {
	root, _, write, run := instanceFixture(t)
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
	mlir := filepath.Join(cacheDir(root), "mlir")
	t.Setenv("MARMOT_TIER1", "0")
	b, log := run("both", "shared shared")
	if strings.Count(log, ": separate module") != 2 || len(b.instanceIndex) != 1 || !strings.Contains(log, "1 fallbacks,") {
		t.Fatalf("expected two importers and one fallback\n%s", log)
	}
	var key string
	for k := range b.instanceIndex {
		key = k
	}
	run("both", "shared shared")
	t.Setenv("MARMOT_TIER1", "sync")
	run("both", "shared shared")
	b, log = run("both", "shared shared")
	if !strings.Contains(log, "compiled 0 of ") {
		t.Fatalf("missed optimized build\n%s", log)
	}
	// Both optimized importers have an inline record for Word.
	checkSharedParts(t, b, 2)
	t.Setenv("MARMOT_TIER1", "0")
	part := filepath.Join(mlir, key+".mlir")
	block := func() {
		if err := os.Remove(part); err != nil {
			t.Error(err)
			return
		}
		if err := os.Mkdir(part, 0755); err != nil {
			t.Error(err)
		}
	}
	pairs := 0
	if mixed {
		// Keep the first importer's pin, then prevent the second lookup
		// and save. The cache check file is still valid for the pin.
		old := rootdir.PinHook
		defer func() { rootdir.PinHook = old }()
		var once sync.Once
		rootdir.PinHook = func(p string) {
			if p == part {
				once.Do(block)
			}
		}
		pairs = 1
	} else {
		block()
		for _, k := range b.modKeys {
			if strings.HasSuffix(k, "+"+key) {
				stem, _, _ := strings.Cut(k, "-"+moduleTextVersion)
				if err := os.Remove(filepath.Join(mlir, stem+".mlir")); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	b, log = run("both", "shared shared")
	if strings.Count(log, ": separate module") != 2-pairs {
		t.Fatalf("wrong number of generated importers\n%s", log)
	}
	checkSharedParts(t, b, pairs)
}

func checkSharedParts(t *testing.T, b *build, wantPairs int) {
	t.Helper()
	if len(b.partIDs) != 1 || len(b.instanceIndex) != 1 {
		t.Fatalf("got %d parts for %d digests", len(b.partIDs), len(b.instanceIndex))
	}
	pairs := 0
	for _, k := range b.modKeys {
		if strings.Contains(k, "+"+instancePrefix) {
			pairs++
		}
	}
	if pairs != wantPairs {
		t.Fatalf("got %d paired jobs, want %d", pairs, wantPairs)
	}
	const name = "github.com/Gaurav-Gosain/marmot/"
	list, err := os.ReadFile(filepath.Join(b.work, "pcln.frags"))
	if err != nil {
		t.Fatal(err)
	}
	files := strings.Split(strings.TrimSpace(string(list)), "\n")
	found := map[string]bool{}
	defs := 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		curr := ""
		for row := range strings.Lines(string(data)) {
			if strings.HasPrefix(row, "F\t") {
				_, rest, _ := strings.Cut(row, "\t")
				_, curr, _ = strings.Cut(strings.TrimSpace(rest), "\t")
				if curr == name+"g.Word[int]" {
					defs++
				}
			}
			if strings.HasPrefix(row, "N\t") && strings.HasSuffix(row, "\t"+name+"g.Word[int]\n") {
				found[curr] = true
			}
		}
	}
	if defs != 1 {
		t.Fatalf("got %d instance definitions", defs)
	}
	if wantPairs == 2 && (!found[name+"a.Word"] || !found[name+"b.Word"]) {
		t.Fatalf("missing optimized import in %v", found)
	}
}

func TestInstancePartMixed(t *testing.T) {
	for _, firstPrivate := range []bool{true, false} {
		b := build{cfg: Config{Root: t.TempDir(), Emit: "exe"}, work: t.TempDir()}
		for _, i := range []int{1, 0} {
			m := codegen.Module{Text: new(codegen.Text)}
			m.Text.Prepend("module {}\n")
			parts := []codegen.Module{{Text: new(codegen.Text), InstancePart: true}}
			parts[0].Text.Prepend("module { llvm.func @generic() }\n")
			cached := (i == 0) == firstPrivate
			if err := b.spillParts(i, &m, parts, cached, new(atomic.Bool), []string{"a", "b"}, 2); err != nil {
				t.Fatal(err)
			}
			if (m.InstanceKey != "") != cached {
				t.Fatalf("wrong pairing for importer %d", i)
			}
		}
		if len(b.parts) != 1 || len(b.instanceIndex) != 1 || b.partIDs[0] != (partID{0, 1}) {
			t.Fatalf("got %d parts for mixed inputs", len(b.parts))
		}
	}
}

func TestInstancePartRoles(t *testing.T) {
	for i, order := range [][]string{{"lib/cmd", "app"}, {"app", "lib/cmd"}} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			root, _, write, run := instanceFixture(t)
			t.Setenv("MARMOT_TIER1", "0")
			write("lib/go.mod", "module example.org/lib\n\ngo 1.24\n")
			write("lib/tool/tool.go", "package tool\n//go:noinline\nfunc hidden(x int) int { return x*7 }\nfunc Run() int { return hidden(6) }\n")
			write("app/go.mod", "module example.org/app\n\ngo 1.24\nrequire example.org/lib v0.0.0\nreplace example.org/lib => ../lib\n")
			for _, dir := range order {
				write(dir+"/main.go", "package main\nimport \"example.org/lib/tool\"\nfunc main(){println(tool.Run())}\n")
			}
			var keys []string
			for j, dir := range order {
				if j == 1 {
					if err := os.RemoveAll(filepath.Join(cacheDir(root), "mlir")); err != nil {
						t.Fatal(err)
					}
				}
				run(dir, "42")
				files, _ := filepath.Glob(filepath.Join(cacheDir(root), "mlir", "*.mlir"))
				for _, f := range files {
					data, err := os.ReadFile(f)
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Contains(data, []byte("example.org/lib/tool.Run")) || !bytes.Contains(data, []byte("example.org/lib/tool.hidden")) {
						continue
					}
					key := strings.TrimSuffix(filepath.Base(f), ".mlir")
					if bytes.Contains(data, []byte(partsHeader+"2 "+instancePrefix)) != (dir == "lib/cmd") {
						t.Fatalf("wrong role for %s in %s", dir, key)
					}
					keys = append(keys, key)
				}
			}
			if len(keys) != 2 || keys[0] == keys[1] || keys[0][:32] != keys[1][:32] {
				t.Fatalf("role keys %v", keys)
			}
		})
	}
}
