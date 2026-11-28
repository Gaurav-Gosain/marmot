package driver

import (
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestKeepSymbolsSwitch: MARMOT_KEEP_SYMBOLS is off when empty or 0.
func TestKeepSymbolsSwitch(t *testing.T) {
	for v, want := range map[string]bool{"": false, "0": false, "1": true, "yes": true} {
		t.Setenv("MARMOT_KEEP_SYMBOLS", v)
		if got := keepSymbols(); got != want {
			t.Errorf("MARMOT_KEEP_SYMBOLS=%q: keepSymbols() = %v, want %v", v, got, want)
		}
		if got := elfStrip(); (got == "--strip-debug") != want {
			t.Errorf("MARMOT_KEEP_SYMBOLS=%q: elfStrip() = %s", v, got)
		}
	}
}

// TestKeepSymbolsELF checks MARMOT_KEEP_SYMBOLS on Linux: a dev and a
// -release executable keep the symbol table (Go functions and local C
// symbols), and without the switch both have none.
func TestKeepSymbolsELF(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("ELF host only")
	}
	if testing.Short() {
		t.Skip("builds a program")
	}
	root := os.Getenv("MARMOT_ROOT") // a checkout with an installed build (a worktree has none)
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
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod":  "module example.com/keepsym\n\ngo 1.24\n",
		"main.go": "package main\n\nimport \"fmt\"\n\n//go:noinline\nfunc work(n int) int { return n * 7 }\n\nfunc main() { fmt.Println(work(1)) }\n",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"dev", "release"} {
		for _, keep := range []string{"", "0", "1"} {
			t.Run(mode+"-keep"+keep, func(t *testing.T) {
				t.Setenv("MARMOT_KEEP_SYMBOLS", keep)
				out := filepath.Join(src, "p-"+mode+"-"+keep)
				cfg := Config{Root: root, Dir: src, Output: out, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
					Patterns: []string{"."}, Stderr: os.Stderr}
				if mode == "release" {
					cfg.OptLevel, cfg.Dialect, cfg.Release = "3", "go", true
				}
				if _, err := Build(cfg); err != nil {
					t.Fatal(err)
				}
				if msg, err := exec.Command(out).CombinedOutput(); err != nil || string(msg) != "7\n" {
					t.Fatalf("run: %v, %q", err, msg)
				}
				f, err := elf.Open(out)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				syms, err := f.Symbols()
				if keep != "1" {
					if err == nil && len(syms) > 0 {
						t.Fatalf("%d symbols without MARMOT_KEEP_SYMBOLS, want none", len(syms))
					}
					return
				}
				if err != nil {
					t.Fatalf("no symbol table with MARMOT_KEEP_SYMBOLS=1: %v", err)
				}
				var goFunc, local bool
				for _, s := range syms {
					if elf.ST_TYPE(s.Info) != elf.STT_FUNC {
						continue
					}
					if strings.HasPrefix(s.Name, "main.") {
						goFunc = true
					}
					if elf.ST_BIND(s.Info) == elf.STB_LOCAL {
						local = true
					}
				}
				if !goFunc || !local {
					t.Errorf("symbols: a main. function %v, a local function %v; want both (%d symbols)", goFunc, local, len(syms))
				}
				for _, s := range f.Sections {
					if strings.HasPrefix(s.Name, ".debug_") {
						t.Errorf("section %s: the linker's DWARF stays out", s.Name)
					}
				}
			})
		}
	}
}
