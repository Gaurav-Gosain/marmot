package driver

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The modified state of the up-to-date stamp without git status when nothing changed (on by
// default; MARMOT_VCS_CACHE=0 turns it off). git status --porcelain walked the whole worktree
// on every build in a git checkout: about 9 ms of a 24 ms no-change dev build of hello in the
// marmot repository. Its answer (cmd/go's vcs.modified: any line, untracked files included,
// ignored files not) depends only on HEAD, the index, the ignore rules, the git configuration,
// the tracked files and the names in the directories that are not ignored. So when git status
// runs (with --ignored, to learn what it does not look at), the cache records the lstat of
// each of those (size, modification time, mode, and on unix change time and inode), and the next build reuses the answer while
// every one is the same: an edit changes the file, a new or removed file changes its
// directory, an edit of .gitignore or of the configuration changes that file. Paths that git
// ignores, and .git directories, are not recorded, so writes under build/ or other ignored directories do not
// count, as they do not for git. The cache is not written when an entry changed within the
// last 2 s before git status ran (an edit in the same clock tick would not show). The cache is
// keyed by the repository root and holds the commit, so a new commit runs git status again.

func vcsCacheOn() bool { return os.Getenv("MARMOT_VCS_CACHE") != "0" }

// vcsRacy is how recent an entry may be for the cache to be written; a variable for tests.
var vcsRacy = 2 * time.Second

const vcsCacheHeader = "vcsmod v1"

func (b *build) vcsCachePath(top string) string {
	sum := sha256.Sum256([]byte(top))
	return filepath.Join(b.cfg.Root, "build", "cache", "vcsmod-"+hex.EncodeToString(sum[:12]))
}

// lsig is the lstat signature of p (sigOf), or "missing".
func lsig(p string) string {
	st, err := os.Lstat(p)
	if err != nil {
		return "missing"
	}
	return sigOf(st)
}

// sigOf is the signature of a file's lstat: size, modification time, mode, and on unix its
// change time and inode.
func sigOf(st fs.FileInfo) string {
	return fmt.Sprintf("%d %d %o", st.Size(), st.ModTime().UnixNano(), st.Mode()) + statExtra(st)
}

// vcsExtras are the files outside the worktree walk that git status reads: the index, the
// repository's exclude and config files, and the user's and system's git configuration and
// global ignore file (their default places).
func vcsExtras(top string) []string {
	gitdir, common := gitDirsOf(top)
	if gitdir == "" {
		return nil
	}
	home, _ := os.UserHomeDir()
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" && home != "" {
		xdg = filepath.Join(home, ".config")
	}
	out := []string{filepath.Join(gitdir, "index"), filepath.Join(common, "info", "exclude"), filepath.Join(common, "config"), "/etc/gitconfig"}
	if home != "" {
		out = append(out, filepath.Join(home, ".gitconfig"))
	}
	if xdg != "" {
		out = append(out, filepath.Join(xdg, "git", "config"), filepath.Join(xdg, "git", "ignore"))
	}
	return out
}

// gitDirsOf is the git directory of the worktree at top and its common directory (they differ
// in a linked worktree), or "" when top has no .git.
func gitDirsOf(top string) (gitdir, common string) {
	p := filepath.Join(top, ".git")
	fi, err := os.Stat(p)
	if err != nil {
		return "", ""
	}
	gitdir = p
	if !fi.IsDir() {
		data, err := os.ReadFile(p)
		if err != nil {
			return "", ""
		}
		g, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
		if !ok {
			return "", ""
		}
		if !filepath.IsAbs(g) {
			g = filepath.Join(top, g)
		}
		gitdir = g
	}
	common = gitdir
	if data, err := os.ReadFile(filepath.Join(gitdir, "commondir")); err == nil {
		c := strings.TrimSpace(string(data))
		if !filepath.IsAbs(c) {
			c = filepath.Join(gitdir, c)
		}
		common = c
	}
	return gitdir, common
}

// vcsCacheGet returns the cached modified state of the worktree at top for commit rev, and
// whether the cache holds and is still true.
func vcsCacheGet(path, top, rev string) (modified, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, false
	}
	head, rest, _ := bytes.Cut(data, []byte("\n"))
	f := strings.Fields(string(head))
	if len(f) != 4 || f[0]+" "+f[1] != vcsCacheHeader || f[2] != rev || (f[3] != "0" && f[3] != "1") {
		return false, false
	}
	type ent struct{ path, sig string }
	var ents []ent
	sc := bufio.NewScanner(bytes.NewReader(rest))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		kind, tail, ok1 := strings.Cut(sc.Text(), "\t")
		p, sig, ok2 := strings.Cut(tail, "\t")
		if !ok1 || !ok2 {
			return false, false
		}
		if kind == "e" {
			p = filepath.Join(top, filepath.FromSlash(p))
		}
		ents = append(ents, ent{p, sig})
	}
	if sc.Err() != nil || len(ents) == 0 {
		return false, false
	}
	// The stat calls run in parallel: thousands of entries in a large repository.
	var bad atomic.Bool
	var wg sync.WaitGroup
	n := min(runtime.NumCPU(), 8)
	chunk := (len(ents) + n - 1) / n
	for i := 0; i < len(ents); i += chunk {
		part := ents[i:min(i+chunk, len(ents))]
		wg.Go(func() {
			for _, e := range part {
				if bad.Load() {
					return
				}
				if lsig(e.path) != e.sig {
					bad.Store(true)
					return
				}
			}
		})
	}
	wg.Wait()
	if bad.Load() {
		return false, false
	}
	return f[3] == "1", true
}

// vcsStatus parses git status --porcelain --ignored -z: modified (any entry that is not
// ignored) and the ignored paths, relative to the repository root, directories without
// their trailing slash.
func vcsStatus(out []byte) (modified bool, ignored map[string]bool) {
	ignored = map[string]bool{}
	toks := bytes.Split(out, []byte{0})
	for i := 0; i < len(toks); i++ {
		t := string(toks[i])
		if len(t) < 4 {
			continue
		}
		xy, p := t[:2], t[3:]
		if xy == "!!" {
			ignored[strings.TrimSuffix(p, "/")] = true
			continue
		}
		modified = true
		if xy[0] == 'R' || xy[0] == 'C' {
			i++ // the original path of a rename or copy
		}
	}
	return modified, ignored
}

// vcsCachePut walks the worktree at top and writes the cache, unless an entry changed after
// start minus vcsRacy. It is best effort: a failed walk or write leaves no cache.
func vcsCachePut(path, top, rev string, modified bool, ignored map[string]bool, start time.Time) {
	var buf strings.Builder
	m := "0"
	if modified {
		m = "1"
	}
	fmt.Fprintf(&buf, "%s %s %s\n", vcsCacheHeader, rev, m)
	for _, x := range vcsExtras(top) {
		fmt.Fprintf(&buf, "x\t%s\t%s\n", x, lsig(x))
	}
	limit := start.Add(-vcsRacy).UnixNano()
	racy := false
	err := filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(top, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.Name() == ".git" || ignored[rel] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if st.ModTime().UnixNano() >= limit {
			racy = true
			return filepath.SkipAll
		}
		fmt.Fprintf(&buf, "e\t%s\t%s\n", rel, sigOf(st))
		return nil
	})
	if err != nil || racy {
		return
	}
	if os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
	tmp := fmt.Sprintf("%s.%d", path, os.Getpid())
	if os.WriteFile(tmp, []byte(buf.String()), 0o644) == nil {
		_ = os.Rename(tmp, path) // only a cache
	}
}

// gitModifiedCached is gitModified with the cache: the cached answer when it holds, else git
// status --porcelain --ignored, whose answer then fills the cache.
func (b *build) gitModifiedCached(dir, top, rev string) func() (modified, ok bool) {
	if !vcsCacheOn() || top == "" {
		return gitModified(dir)
	}
	path := b.vcsCachePath(top)
	if m, ok := vcsCacheGet(path, top, rev); ok {
		return func() (bool, bool) { return m, true }
	}
	start := time.Now()
	c := exec.Command("git", "-C", dir, "status", "--porcelain", "--ignored", "-z")
	c.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	var out bytes.Buffer
	c.Stdout = &out
	if err := c.Start(); err != nil {
		return func() (bool, bool) { return false, false }
	}
	return func() (bool, bool) {
		if err := c.Wait(); err != nil {
			return false, false
		}
		modified, ignored := vcsStatus(out.Bytes())
		vcsCachePut(path, top, rev, modified, ignored, start)
		return modified, true
	}
}
