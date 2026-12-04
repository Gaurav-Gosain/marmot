package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// A runtime bitcode file from another LLVM than the backend's stops the
// build with the cause. The case: runtime/core built with the system clang
// 23 gave rtcore.bc an intrinsic name (llvm.returnaddress.p0) that the LLVM
// 22 backend kept as a symbol, and -release links failed with an undefined
// reference. The backend here is a script that reports an LLVM version.
func TestRuntimeBitcodeProducer(t *testing.T) {
	clang := llvmTool("clang")
	if !fileExists(clang) {
		t.Skip("no clang")
	}
	dir := t.TempDir()
	src, bc := filepath.Join(dir, "x.c"), filepath.Join(dir, "x.bc")
	if err := os.WriteFile(src, []byte("void *f(void) { return __builtin_return_address(0); }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(clang, "-c", "-emit-llvm", "-o", bc, src).CombinedOutput(); err != nil {
		t.Fatalf("clang: %v\n%s", err, out)
	}
	prod, err := bitcodeProducer(bc)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(clang, "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`clang version ([0-9][0-9.]*)`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("no version in clang --version: %s", out)
	}
	if want := "LLVM" + string(m[1]); prod != want {
		t.Fatalf("producer of clang's bitcode %q, want %q", prod, want)
	}
	for _, c := range []struct {
		backend string // the version the fake backend reports
		fail    bool
	}{{string(m[1]), false}, {"99.0.0", true}} {
		root := t.TempDir()
		bin := filepath.Join(root, "build", "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		script := "#!/bin/sh\necho 'LLVM (http://llvm.org/):'\necho '  LLVM version " + c.backend + "'\n"
		if err := os.WriteFile(filepath.Join(bin, "marmot-backend"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		b := &build{cfg: Config{Root: root}}
		err := b.checkRuntimeBitcode(bc)
		if !c.fail {
			// Twice: the second answer comes from the memo, which once
			// returned its "no mismatch" mark as an error.
			for i := 0; i < 2 && err == nil; i++ {
				err = b.checkRuntimeBitcode(bc)
			}
			if err != nil {
				t.Errorf("backend LLVM %s: %v", c.backend, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("backend LLVM %s: bitcode from LLVM %s passed", c.backend, m[1])
			continue
		}
		for _, s := range []string{"was built by LLVM " + string(m[1]), "the backend uses LLVM 99.0.0", "make -C runtime/core LLVM="} {
			if !strings.Contains(err.Error(), s) {
				t.Errorf("the error does not say %q: %v", s, err)
			}
		}
	}
}

// With LLVM_BIN set, no build step runs an LLVM tool from PATH: a clang
// that fails first on PATH must not matter, for a cgo program in dev and
// in -release (cgo's C, the runtime bitcode, the link).
func TestLLVMToolsNotFromPath(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a cgo program twice")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	clang := llvmTool("clang")
	if !fileExists(clang) {
		t.Skip("no clang")
	}
	fake := t.TempDir()
	// LLVM's tools only: the system linker (ld) is not LLVM's.
	for _, name := range []string{"clang", "clang-22", "ld.lld", "llvm-link", "llvm-ar", "llvm-objcopy", "llvm-nm"} {
		script := "#!/bin/sh\necho \"" + name + " from PATH was run: $*\" >&2\nexit 97\n"
		if err := os.WriteFile(filepath.Join(fake, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("LLVM_BIN", filepath.Dir(clang))
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	src := t.TempDir()
	for f, text := range map[string]string{
		"go.mod":  "module example.com/llvmpath\n\ngo 1.24\n",
		"main.go": "package main\n\n// int add(int a, int b) { return a + b; }\nimport \"C\"\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(int(C.add(2, 3))) }\n",
	} {
		if err := os.WriteFile(filepath.Join(src, f), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"dev", "release"} {
		out := filepath.Join(t.TempDir(), "p")
		cfg := Config{Root: root, Dir: src, Output: out, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
			Patterns: []string{"."}, Stderr: os.Stderr}
		if mode == "release" {
			cfg.OptLevel, cfg.Dialect, cfg.Release = "3", "go", true
		}
		if _, err := Build(cfg); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if msg, err := exec.Command(out).CombinedOutput(); err != nil || strings.TrimSpace(string(msg)) != "5" {
			t.Errorf("%s: the program gave %q (%v)", mode, msg, err)
		}
	}
}

// No code runs an LLVM tool by its bare name: a bare name is whatever PATH
// has, which can be another LLVM than the backend's. LLVMTool (llvm.go)
// resolves them: LLVM_BIN, the install record, Homebrew, then PATH.
func TestNoBareLLVMTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix paths")
	}
	tools := `(clang|clang\+\+|clang-22|ld\.lld|lld|llvm-[a-z0-9-]+|wasm-ld|opt|llc|mlir-opt|mlir-translate)`
	bare := regexp.MustCompile(`(exec\.Command(Context)?\((ctx, )?|exec\.LookPath\(|cc = |CC: )"` + tools + `"`)
	var bad []string
	for _, top := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(top, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || strings.HasSuffix(p, "/driver/llvm.go") {
				return nil
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(data), "\n") {
				if bare.MatchString(line) {
					bad = append(bad, p+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(bad) > 0 {
		t.Errorf("LLVM tools run by bare name (use LLVMTool):\n%s", strings.Join(bad, "\n"))
	}
}

// runtime/core's Makefile takes LLVM from LLVM_BIN as the driver does. Its
// default was /usr, so a runtime built with make and no LLVM= used the
// system clang, which can be another LLVM (23 against the backend's 22).
func TestRuntimeMakefileLLVM(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("no make")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "llvm-x")
	cmd := exec.Command("make", "-s", "-C", filepath.Join(root, "runtime", "core"), "print-llvm", "LLVM_BIN="+filepath.Join(dir, "bin"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make: %v\n%s", err, out)
	}
	if got, want := strings.TrimSpace(string(out)), dir+" "+filepath.Join(dir, "bin", "clang"); !strings.HasSuffix(got, want) {
		t.Errorf("with LLVM_BIN=%s/bin the Makefile uses %q, want %q", dir, got, want)
	}
}
