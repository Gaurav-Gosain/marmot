package loader

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// The loader's go list calls must not run git: they read package lists, and in a git
// checkout go list stamped the main package's version control state for each call (seven git
// processes for a -release build of hello in the marmot repository). A git on PATH that leaves
// a mark and fails stands in for the real one, in a module inside a hand-made .git layout (no
// commit, no identity).
func TestInputFilesNoGit(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	if runtime.GOOS == "windows" {
		t.Skip("the fake git is a shell script")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "lib", "src")); err != nil {
		t.Skip("no lib/src in the repository root")
	}
	bin, mark := t.TempDir(), filepath.Join(t.TempDir(), "git-ran")
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\ntouch "+mark+"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	repo := t.TempDir()
	dir := filepath.Join(repo, "hello")
	for _, d := range []string{".git/objects", ".git/refs/heads", "hello"} {
		if err := os.MkdirAll(filepath.Join(repo, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for f, s := range map[string]string{
		filepath.Join(repo, ".git", "HEAD"): "ref: refs/heads/main\n",
		filepath.Join(dir, "go.mod"):        "module example.com/hello\n\ngo 1.24\n",
		filepath.Join(dir, "main.go"):       "package main\n\nfunc main() { println(\"hello\") }\n",
	} {
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, _, err := InputFiles(Config{Dir: dir, Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("InputFiles listed no files")
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the loader's go list ran git")
	}
}
