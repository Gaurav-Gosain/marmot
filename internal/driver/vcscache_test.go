package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestVCSStatusParse: the porcelain -z parser counts any entry that is not ignored as a
// change, skips the original path of a rename, and collects ignored paths without their slash.
func TestVCSStatusParse(t *testing.T) {
	m, ign := vcsStatus([]byte("!! build/\x00!! a/b.o\x00"))
	if m || !ign["build"] || !ign["a/b.o"] {
		t.Errorf("only ignored entries: modified=%v ignored=%v", m, ign)
	}
	m, ign = vcsStatus([]byte("R  new.go\x00old.go\x00!! x/\x00"))
	if !m || !ign["x"] || ign["old.go"] {
		t.Errorf("a rename: modified=%v ignored=%v", m, ign)
	}
	if m, _ := vcsStatus(nil); m {
		t.Error("no output: modified")
	}
}

// TestVCSCacheMatrix: in a clone of this repository, the cached modified state equals git
// status --porcelain (cmd/go's vcs.modified) through a series of changes: clean, a tracked edit
// and its revert, an untracked file and its removal (in the root and in a subdirectory), files under an ignored directory (which
// keep the cache), an empty directory, a deleted tracked file and its restore, an edit that
// keeps the size and the modification time, and a .gitignore edit. After each change the old
// cache entry must no longer hold, except for writes that git ignores. No commit is made.
func TestVCSCacheMatrix(t *testing.T) {
	if testing.Short() {
		t.Skip("clones the repository")
	}
	top, err := exec.Command("git", "-C", "../..", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skip("not in a git checkout")
	}
	c := filepath.Join(t.TempDir(), "clone")
	if out, err := exec.Command("git", "clone", "-q", "--shared", strings.TrimSpace(string(top)), c).CombinedOutput(); err != nil {
		t.Skipf("git clone: %v %s", err, out)
	}
	t.Setenv("GIT_OPTIONAL_LOCKS", "0")
	old := vcsRacy
	vcsRacy = 0 // the test changes files right before each check; nanosecond times tell them apart
	defer func() { vcsRacy = old }()
	rev, ctop, found, ok := gitHeadFast(c)
	if !found || !ok {
		t.Fatalf("gitHeadFast(%s): found=%v ok=%v", c, found, ok)
	}
	b := &build{cfg: Config{Root: t.TempDir()}}
	path := b.vcsCachePath(ctop)
	tracked := func() string {
		out, err := exec.Command("git", "-C", c, "ls-files", "go.mod").Output()
		if err != nil || strings.TrimSpace(string(out)) == "" {
			t.Fatal("no tracked go.mod")
		}
		return filepath.Join(c, "go.mod")
	}()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", c}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// check compares with git status, and whether the cache from the step before still held.
	step := 0
	check := func(name string, keep bool) {
		t.Helper()
		step++
		out, err := exec.Command("git", "-C", c, "status", "--porcelain").Output()
		if err != nil {
			t.Fatal(err)
		}
		want := len(strings.TrimSpace(string(out))) > 0
		if step > 1 {
			if _, held := vcsCacheGet(path, ctop, rev); held != keep {
				t.Errorf("%s: the cache of the step before held=%v, want %v", name, held, keep)
			}
		}
		got, ok := b.gitModifiedCached(c, ctop, rev)()
		if !ok || got != want {
			t.Errorf("%s: modified=%v (ok %v), git status says %v:\n%s", name, got, ok, want, out)
		}
		m, held := vcsCacheGet(path, ctop, rev)
		if !held || m != want {
			t.Errorf("%s: cache after the check: modified=%v held=%v, want %v", name, m, held, want)
		}
	}
	check("clean", false)
	write(tracked, mustRead(t, tracked)+"// edit\n")
	check("tracked edit", false)
	git("checkout", "--", "go.mod")
	check("tracked edit reverted", false)
	write(filepath.Join(c, "untracked.txt"), "x")
	check("untracked file", false)
	os.Remove(filepath.Join(c, "untracked.txt"))
	check("untracked file removed", false)
	// Below the root only the subdirectory changes: its own record must end the cache.
	write(filepath.Join(c, "internal", "untracked.txt"), "x")
	check("untracked file in a subdirectory", false)
	os.Remove(filepath.Join(c, "internal", "untracked.txt"))
	check("untracked file in a subdirectory removed", false)
	write(filepath.Join(c, "build", "x.o"), "x")
	check("first file under the ignored build/ (the root directory changes)", false)
	write(filepath.Join(c, "build", "y.o"), "y")
	write(filepath.Join(c, "build", "sub", "z.o"), "z")
	check("more files under the ignored build/", true)
	if err := os.Mkdir(filepath.Join(c, "emptydir"), 0o755); err != nil {
		t.Fatal(err)
	}
	check("empty directory", false)
	os.Remove(filepath.Join(c, "emptydir"))
	check("empty directory removed", false)
	os.Remove(tracked)
	check("tracked file deleted", false)
	git("checkout", "--", "go.mod")
	check("tracked file restored", false)
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		st, _ := os.Stat(tracked)
		data := []byte(mustRead(t, tracked))
		data[0] ^= 0x20 // same size
		if err := os.WriteFile(tracked, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(tracked, st.ModTime(), st.ModTime()); err != nil {
			t.Fatal(err)
		}
		check("edit that keeps the size and the modification time", false)
		git("checkout", "--", "go.mod")
		check("that edit reverted", false)
	}
	gi := filepath.Join(c, ".gitignore")
	write(gi, mustRead(t, gi)+"go.sum\n")
	check(".gitignore edit", false)
	git("checkout", "--", ".gitignore")
	check(".gitignore edit reverted", false)
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
