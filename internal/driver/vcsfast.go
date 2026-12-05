package driver

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// The version control part of the up-to-date stamp without git rev-parse
// and git log (on by default; MARMOT_VCS_FAST=0 turns it off). A fully cached build ran three
// git processes before it could say "up to date" (stampVCSKey), about 10 ms
// of a 20 ms warm build on Linux in the marmot repository. With the
// fast reader, the commit comes from the repository's files (HEAD, the loose ref
// or packed-refs, through the gitdir and commondir files of a worktree),
// and git status --porcelain, the only command left, starts at the
// beginning of buildStamp and runs while the input files are hashed. The
// commit time is not in the key: it follows from the commit. The build
// info of a linked executable is computed as before (gitState).
//
// The fast reader gives up, and the stamp takes the old path, for anything
// it does not know: GIT_DIR or GIT_WORK_TREE set, a reftable repository, a
// ref it cannot resolve, a HEAD that is not a ref or a hash.

func vcsFast() bool { return os.Getenv("MARMOT_VCS_FAST") != "0" }

// gitHeadFast returns the commit of HEAD and the repository root of the
// repository holding dir. ok is false when the fast reader cannot tell;
// found is false (with ok true) when dir is in no repository.
func gitHeadFast(dir string) (rev, top string, found, ok bool) {
	if os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_WORK_TREE") != "" || os.Getenv("GIT_COMMON_DIR") != "" {
		return "", "", false, false
	}
	d, err := filepath.Abs(dir)
	if err != nil {
		return "", "", false, false
	}
	var gitdir string
	for {
		p := filepath.Join(d, ".git")
		if fi, err := os.Stat(p); err == nil {
			if fi.IsDir() {
				gitdir = p
			} else {
				data, err := os.ReadFile(p)
				if err != nil {
					return "", "", false, false
				}
				g, okp := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
				if !okp {
					return "", "", false, false
				}
				if !filepath.IsAbs(g) {
					g = filepath.Join(d, g)
				}
				gitdir = g
			}
			top = d
			break
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", "", false, true
		}
		d = parent
	}
	common := gitdir
	if data, err := os.ReadFile(filepath.Join(gitdir, "commondir")); err == nil {
		c := strings.TrimSpace(string(data))
		if !filepath.IsAbs(c) {
			c = filepath.Join(gitdir, c)
		}
		common = c
	}
	if _, err := os.Stat(filepath.Join(common, "reftable")); err == nil {
		return "", "", false, false
	}
	head, err := os.ReadFile(filepath.Join(gitdir, "HEAD"))
	if err != nil {
		return "", "", false, false
	}
	h := strings.TrimSpace(string(head))
	for range 5 { // a symbolic ref may name another one
		ref, isRef := strings.CutPrefix(h, "ref: ")
		if !isRef {
			if isHash(h) {
				return h, top, true, true
			}
			return "", "", false, false
		}
		// Per-worktree refs (HEAD, refs/bisect, ...) live in gitdir; branches in common.
		next := ""
		for _, base := range []string{gitdir, common} {
			if data, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(ref))); err == nil {
				next = strings.TrimSpace(string(data))
				break
			}
		}
		if next == "" {
			next = packedRef(common, ref)
		}
		if next == "" {
			return "", "", false, false // an unborn branch, or a ref we cannot see: the old path decides
		}
		h = next
	}
	return "", "", false, false
}

func isHash(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// packedRef looks ref up in the packed-refs file of the common git dir.
func packedRef(common, ref string) string {
	f, err := os.Open(filepath.Join(common, "packed-refs"))
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' || line[0] == '^' {
			continue
		}
		hash, name, ok := strings.Cut(line, " ")
		if ok && name == ref && isHash(hash) {
			return hash
		}
	}
	return ""
}

// gitModified starts git status --porcelain in the repository holding dir
// and returns a function that waits for it: modified as cmd/go defines it
// (untracked files count), ok false when git failed.
func gitModified(dir string) func() (modified, ok bool) {
	c := exec.Command("git", "-C", dir, "status", "--porcelain")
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
		return len(bytes.TrimSpace(out.Bytes())) > 0, true
	}
}

// stampVCSStart begins the version control part of the stamp. The returned
// function gives the key; its git status runs meanwhile. With
// MARMOT_VCS_FAST=0 it is stampVCSKey, the old path.
func (b *build) stampVCSStart() func() string {
	if !vcsFast() || b.buildVCS() == "false" || b.cfg.Test {
		return b.stampVCSKey
	}
	rev, top, found, ok := gitHeadFast(b.cfg.Dir)
	if !ok {
		return b.stampVCSKey
	}
	if !found {
		return func() string { return "vcs none" }
	}
	wait := b.gitModifiedCached(b.cfg.Dir, top, rev) // git status only when something changed (vcscache.go)
	return func() string {
		modified, ok := wait()
		if !ok {
			return b.stampVCSKey()
		}
		return fmt.Sprintf("vcs fast %s %v", rev, modified)
	}
}

// startVCSKey starts the version control part of the stamp at the top of run1, so git status
// runs while the checks before the stamp (checkRuntime, checkSources) and the input listing
// run: on a no-change build in a git checkout, git status was the critical path. The key is
// computed once. A build that stops before its stamp waits for git in a closer, so no git
// process outlives run1.
func (b *build) startVCSKey() {
	get := b.stampVCSStart()
	var once sync.Once
	var key string
	b.vcsEarly = func() string {
		once.Do(func() { key = get() })
		return key
	}
	b.closers = append(b.closers, func() error {
		b.vcsEarly()
		return nil
	})
}
