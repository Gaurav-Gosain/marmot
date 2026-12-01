package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestVCSFastMatrix compares the fast reader with the git commands
// (gitState, the path build info uses) in each directory of
// MARMOT_VCS_MATRIX (a list separated by the path list separator): a clone,
// packed refs after git gc, a detached HEAD, a tag checkout, a linked
// worktree, a submodule, a shallow clone, an empty repository. Where the fast
// reader answers, its commit, its repository and the modified state must be
// git's; where it gives up, the stamp takes the old path. A job script makes
// the repositories (no commits: none needs an identity).
func TestVCSFastMatrix(t *testing.T) {
	dirs := os.Getenv("MARMOT_VCS_MATRIX")
	if dirs == "" {
		t.Skip("set MARMOT_VCS_MATRIX to the directories to compare")
	}
	for _, dir := range filepath.SplitList(dirs) {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			old, oldOK := gitState(dir)
			rev, top, found, ok := gitHeadFast(dir)
			if !ok {
				t.Logf("%s: the fast reader gives up; the old path decides (git: ok=%v)", dir, oldOK)
				return
			}
			if found != oldOK {
				t.Fatalf("%s: fast found=%v, git ok=%v", dir, found, oldOK)
			}
			if !found {
				return
			}
			if rev != old.rev {
				t.Errorf("%s: fast commit %s, git %s", dir, rev, old.rev)
			}
			if evalPath(t, top) != evalPath(t, old.top) {
				t.Errorf("%s: fast top %s, git %s", dir, top, old.top)
			}
			modified, mok := gitModified(dir)()
			if !mok || modified != old.modified {
				t.Errorf("%s: fast modified=%v (ok %v), git %v", dir, modified, mok, old.modified)
			}
			t.Setenv("MARMOT_VCS_FAST", "1")
			b := &build{cfg: Config{Dir: dir}}
			if k := b.stampVCSStart()(); !strings.HasPrefix(k, "vcs fast "+old.rev+" ") {
				t.Errorf("%s: fast stamp key %q", dir, k)
			}
		})
	}
}

func evalPath(t *testing.T, p string) string {
	t.Helper()
	if q, err := filepath.EvalSymlinks(p); err == nil {
		return q
	}
	return p
}
