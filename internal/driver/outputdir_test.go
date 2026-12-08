package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestBuildOutputMissingDir: -o in a directory that does not exist yet
// (dist/a/goplz) builds, as go build does. The executable went through
// llvm-objcopy, which failed with "No such file or directory".
func TestBuildOutputMissingDir(t *testing.T) {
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
	src := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":  "module example.com/outdir\n\ngo 1.24\n",
		"main.go": "package main\n\nfunc main() { println(\"ok\") }\n",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, emit := range []string{"exe", "llvm"} {
		t.Run(emit, func(t *testing.T) {
			out := filepath.Join(src, "dist-"+emit, "a", "prog")
			cfg := Config{Root: root, Dir: src, Output: out, OptLevel: "2", Emit: emit, Dialect: "llvm",
				Patterns: []string{"."}, Stderr: os.Stderr}
			got, err := Build(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if got != out {
				t.Errorf("Build wrote %s, want %s", got, out)
			}
			if _, err := os.Stat(out); err != nil {
				t.Fatal(err)
			}
			if emit == "exe" {
				if msg, err := exec.Command(out).CombinedOutput(); err != nil || string(msg) != "ok\n" {
					t.Fatalf("run: %v, %q", err, msg)
				}
			}
		})
	}
}
