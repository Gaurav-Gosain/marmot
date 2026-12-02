package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Hand-made repository layouts (no git process, no commits): a loose ref,
// a packed ref, a loose ref over a packed one, a detached HEAD, a symbolic
// ref to a ref, a linked worktree (gitdir and commondir files), a
// subdirectory, an unborn branch, reftable, GIT_DIR, and no repository.
func TestGitHeadFast(t *testing.T) {
	h1, h2 := strings.Repeat("1", 40), strings.Repeat("2", 40)
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo := func(t *testing.T) (string, string) {
		r := t.TempDir()
		g := filepath.Join(r, ".git")
		write(filepath.Join(g, "HEAD"), "ref: refs/heads/main\n")
		return r, g
	}
	want := func(name, dir, rev, top string, found, ok bool) {
		t.Helper()
		gr, gt, gf, gok := gitHeadFast(dir)
		if gr != rev || gf != found || gok != ok || top != "" && gt != top {
			t.Errorf("%s: gitHeadFast = %q %q found=%v ok=%v, want %q %q found=%v ok=%v", name, gr, gt, gf, gok, rev, top, found, ok)
		}
	}
	t.Run("loose", func(t *testing.T) {
		r, g := repo(t)
		write(filepath.Join(g, "refs/heads/main"), h1+"\n")
		want("loose ref", r, h1, r, true, true)
		os.MkdirAll(filepath.Join(r, "a", "b"), 0o755)
		want("subdirectory", filepath.Join(r, "a", "b"), h1, r, true, true)
	})
	t.Run("packed", func(t *testing.T) {
		r, g := repo(t)
		write(filepath.Join(g, "packed-refs"), "# pack-refs with: peeled fully-peeled sorted\n"+h2+" refs/heads/main\n^"+h1+"\n")
		want("packed ref", r, h2, r, true, true)
		write(filepath.Join(g, "refs/heads/main"), h1+"\n")
		want("loose over packed", r, h1, r, true, true)
	})
	t.Run("detached", func(t *testing.T) {
		r, g := repo(t)
		write(filepath.Join(g, "HEAD"), h2+"\n")
		want("detached HEAD", r, h2, r, true, true)
	})
	t.Run("symref", func(t *testing.T) {
		r, g := repo(t)
		write(filepath.Join(g, "HEAD"), "ref: refs/heads/alias\n")
		write(filepath.Join(g, "refs/heads/alias"), "ref: refs/heads/main\n")
		write(filepath.Join(g, "refs/heads/main"), h1+"\n")
		want("symbolic ref", r, h1, r, true, true)
	})
	t.Run("worktree", func(t *testing.T) {
		r, g := repo(t)
		write(filepath.Join(g, "refs/heads/side"), h2+"\n")
		wg := filepath.Join(g, "worktrees", "wt")
		write(filepath.Join(wg, "HEAD"), "ref: refs/heads/side\n")
		write(filepath.Join(wg, "commondir"), "../..\n")
		wt := filepath.Join(t.TempDir(), "wt")
		write(filepath.Join(wt, ".git"), "gitdir: "+wg+"\n")
		want("linked worktree", wt, h2, wt, true, true)
		_ = r
	})
	t.Run("unborn", func(t *testing.T) {
		r, _ := repo(t)
		want("unborn branch", r, "", "", false, false)
	})
	t.Run("reftable", func(t *testing.T) {
		r, g := repo(t)
		os.MkdirAll(filepath.Join(g, "reftable"), 0o755)
		write(filepath.Join(g, "refs/heads/main"), h1+"\n")
		want("reftable", r, "", "", false, false)
	})
	t.Run("GIT_DIR", func(t *testing.T) {
		r, g := repo(t)
		write(filepath.Join(g, "refs/heads/main"), h1+"\n")
		t.Setenv("GIT_DIR", g)
		want("GIT_DIR set", r, "", "", false, false)
	})
}

// In the repository this test runs in, if any: the fast reader agrees with
// git rev-parse, and the fast key has git's commit and modified state.
func TestGitHeadFastHere(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Skip("not in a git checkout with a commit (an archive)")
	}
	head := strings.TrimSpace(string(out))
	rev, _, found, ok := gitHeadFast(".")
	if !ok {
		t.Skip("the fast reader gives up here (GIT_DIR, reftable, ...): the old path decides")
	}
	if !found || rev != head {
		t.Fatalf("gitHeadFast = %q found=%v, want %q", rev, found, head)
	}
	st, err := exec.Command("git", "status", "--porcelain").Output()
	if err != nil {
		t.Fatal(err)
	}
	modified := len(strings.TrimSpace(string(st))) > 0
	t.Setenv("MARMOT_VCS_FAST", "")
	b := &build{cfg: Config{Dir: "."}}
	if got, want := b.stampVCSStart()(), "vcs fast "+head+" "+map[bool]string{true: "true", false: "false"}[modified]; got != want {
		t.Errorf("fast key %q, want %q", got, want)
	}
	t.Setenv("MARMOT_VCS_FAST", "0")
	if got := b.stampVCSStart()(); strings.HasPrefix(got, "vcs fast") {
		t.Errorf("MARMOT_VCS_FAST=0: key %q, want the old key", got)
	}
}
