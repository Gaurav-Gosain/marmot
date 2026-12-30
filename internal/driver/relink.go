package driver

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// The relink after background tier 1. A round of the runner makes new -O2
// objects, so the executable of a source that did not change has a better
// version: the same modules, linked again. That link needs the whole build
// (go list, type check, link: 7 s of CPU for tuios), and a build without a
// change must not wait for it. Such a build copies the executable it has,
// which is correct, and starts this same command again in the background
// with MARMOT_RELINK=1. That process links into the executable cache, so a
// later build copies the better executable.

// relinkProcess: this process is the background relink. The variable leaves
// the environment at once: the go list signature and the stamp cover the
// environment, and both must be those of the build that started this one.
var relinkProcess = func() bool {
	on := os.Getenv("MARMOT_RELINK") == "1"
	_ = os.Unsetenv("MARMOT_RELINK") // fails only for a name that is not valid
	return on
}()

func relinking() bool { return relinkProcess }

// tier1Epoch names the round of background tier 1 whose objects this build
// can link, or "" when it links none.
func (b *build) tier1Epoch() string {
	if !b.tier1() {
		return ""
	}
	fi, err := os.Stat(filepath.Join(b.tier1Spool(), "epoch"))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d %d", fi.Size(), fi.ModTime().UnixNano())
}

// canRelink reports whether this build may leave the link of newer objects
// to a background process: the caller gave its command line, and does not
// wait for tier 1 (MARMOT_TIER1=sync).
func (b *build) canRelink() bool {
	return len(b.cfg.Command) > 0 && !tier1Sync() && !relinking()
}

func (b *build) relinkLock() (*os.File, error) {
	return os.OpenFile(filepath.Join(b.tier1Spool(), "relink.lock"), os.O_CREATE|os.O_RDWR, 0o644)
}

// startRelink runs this build's command again in the background, at the
// lowest priority and in its own session. One relink runs at a time.
func (b *build) startRelink() {
	lock, err := b.relinkLock()
	if err != nil {
		b.logf("relink: %v", err)
		return
	}
	free := tryLock(lock)
	_ = lock.Close() // the background process takes the lock itself
	if !free {
		b.logf("relink: one runs already")
		return
	}
	argv := b.cfg.Command
	if nice, err := exec.LookPath("nice"); err == nil {
		argv = append([]string{nice, "-n", "19"}, argv...)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = b.cfg.Dir
	cmd.SysProcAttr = sessionAttr()
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return strings.HasSuffix(k, "PROFILE") && strings.HasPrefix(k, "MARMOT_")
	}), "MARMOT_RELINK=1")
	if f, err := os.Create(filepath.Join(b.tier1Spool(), "relink.log")); err == nil {
		cmd.Stdout, cmd.Stderr = f, f
		defer func() { _ = f.Close() }() // the child has its own copy
	}
	if err := cmd.Start(); err != nil {
		b.logf("relink: %v", err)
		return
	}
	b.logf("relink: started")
	go func() { _ = cmd.Wait() }() // it reports through its log
}

// beginRelink makes this process the background relink: its executable goes
// only to the cache. ok is false when another relink runs.
func (b *build) beginRelink() (ok bool) {
	lock, err := b.relinkLock()
	if err != nil || !tryLock(lock) {
		return false
	}
	b.closers = append(b.closers, lock.Close)
	b.cfg.Output = filepath.Join(b.work, "relink")
	return true
}
