package driver

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// Automatic background install-std, opt-in with MARMOT_STD_AUTO=1. A dev
// build with background tier 1 on, on a machine where marmot install-std has
// not run for this toolchain and target, starts it in the background after
// its own tier 1 runner, so later first builds of other programs link the
// standard library at -O 2. The build never waits. It runs only when the run
// can pay off and costs the user nothing they wait for:
//   - not under CI (fresh machines, the cache is not kept);
//   - on a terminal or under a coding agent;
//   - with no keyed MARMOT_ switch set, so it fills the default keys;
//   - for the host target, on Unix;
//   - with at least 1 GB of cache headroom (the trim evicts the user's own
//     older modules first); else a hint, at most once a day.
// The run takes no build slot, uses half the CPUs (at most 2 on a machine
// with 8 GB or less) at the lowest priority, and holds an flock on
// stdauto/std.lock, so one runs at a time and a killed run leaves no stale
// lock. The marker (StdAutoMarker, in cache/stdauto, which the cache trim
// skips) says "wait <unix time>" from the start of a run, so a killed run
// waits a day before the next try; install-std writes "ok" when it ends
// well, also when a user runs it by hand. Compiled output does not change:
// a build links the objects background tier 1 would make later, only sooner.

const (
	stdAutoEnv      = "MARMOT_STD_AUTO"
	stdAutoHeadroom = int64(1) << 30
	stdAutoWait     = 24 * time.Hour
)

// stdAutoState is what the decision reads.
type stdAutoState struct {
	tier1, ci, interactive, keyed, native, unix bool
	marker                                      string    // "", "ok" or "wait"
	waitSince                                   time.Time // marker "wait": when
	headroom                                    int64     // cap minus size; -1 without a cap
	now                                         time.Time
}

// stdAutoDecide returns "run", "hint" or "" and the reason.
func stdAutoDecide(s stdAutoState) (action, reason string) {
	switch {
	case !s.tier1:
		return "", "background tier 1 is off"
	case s.ci:
		return "", "CI is set"
	case !s.interactive:
		return "", "no terminal and no coding agent"
	case s.keyed:
		return "", "a keyed MARMOT_ switch is set"
	case !s.native || !s.unix:
		return "", "not the host target on Unix"
	case s.marker == "ok":
		return "", "installed"
	case s.marker == "wait" && s.now.Sub(s.waitSince) < stdAutoWait:
		return "", "waiting after a failed run or a hint"
	case s.headroom >= 0 && s.headroom < stdAutoHeadroom:
		return "hint", "under 1 GB of cache headroom"
	}
	return "run", "not installed"
}

// readStdAutoMarker reads a marker file.
func readStdAutoMarker(path string) (kind string, since time.Time) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", time.Time{}
	}
	f := strings.Fields(string(data))
	if len(f) == 0 {
		return "", time.Time{}
	}
	if f[0] == "wait" && len(f) > 1 {
		if t, err := strconv.ParseInt(f[1], 10, 64); err == nil {
			return "wait", time.Unix(t, 0)
		}
	}
	return f[0], time.Time{}
}

// StdAutoMarker is the marker file of the toolchain at root for the host
// target, in cache/stdauto (rootdir's trim skips that directory).
func StdAutoMarker(root string) string {
	b := &build{cfg: Config{Root: root}, goos: runtime.GOOS, goarch: runtime.GOARCH}
	return filepath.Join(stdAutoDir(root), "std-"+b.stdAutoToolchain()+"-"+b.goos+"-"+b.goarch)
}

func stdAutoDir(root string) string { return filepath.Join(cacheDir(root), "stdauto") }

// WriteStdAutoMarker records the state of the install for the toolchain:
// "ok", or "wait <now>" (a run started, failed or was killed, or a hint).
func WriteStdAutoMarker(path string, ok bool) error {
	s := "ok\n"
	if !ok {
		s = fmt.Sprintf("wait %d\n", time.Now().Unix())
	}
	return os.WriteFile(path, []byte(s), 0o644)
}

// keyedSwitchSet reports whether the environment has a MARMOT_ variable that
// enters the cache keys (as writeNoFlags hashes them).
func keyedSwitchSet(environ []string) bool {
	for _, e := range environ {
		k, _, _ := strings.Cut(e, "=")
		if strings.HasPrefix(k, "MARMOT_") && !noCodeEffect[k] && !strings.HasPrefix(k, "MARMOT_DEBUG_") {
			return true
		}
	}
	return false
}

// ciSet reports whether a CI system runs the build.
func ciSet(getenv func(string) string) bool {
	v := strings.ToLower(getenv("CI"))
	return v != "" && v != "0" && v != "false"
}

// stdAutoToolchain names the toolchain: the marmot binary and the tool IDs.
func (b *build) stdAutoToolchain() string {
	h := sha256.New()
	if exe, err := os.Executable(); err == nil {
		fileSig(h, exe)
	}
	b.writeToolIDs(h)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// totalMemMB is the machine's memory in MB, 0 when unknown.
func totalMemMB() int64 {
	switch runtime.GOOS {
	case "linux":
		data, err := os.ReadFile("/proc/meminfo")
		if err != nil {
			return 0
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemTotal:" {
				kb, _ := strconv.ParseInt(f[1], 10, 64)
				return kb >> 10
			}
		}
	case "darwin":
		out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
		if err == nil {
			n, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
			return n >> 20
		}
	}
	return 0
}

// stdAutoJobs is the job count of the background run: half the CPUs, at
// most 2 with 8 GB or less (the all-std build peaks at about 3 GB, beside
// the tier 1 runner).
func stdAutoJobs(cpus int, memMB int64) int {
	j := max(1, cpus/2)
	if memMB > 0 && memMB <= 8<<10 {
		j = min(j, 2)
	}
	return j
}

// stdAutoStart starts marmot install-std in the background; lock is the
// held lock file, which the child keeps (fd 3) until it exits. A variable,
// so tests check the decision without starting a process.
var stdAutoStart = func(root, logPath string, lock *os.File) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	argv := []string{self, "install-std"}
	if nice, err := exec.LookPath("nice"); err == nil {
		argv = append([]string{nice, "-n", "19"}, argv...)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "MARMOT_ROOT="+root, "MARMOT_SLOTS=0", stdAutoEnv+"=0",
		fmt.Sprintf("MARMOT_MAX_JOBS=%d", stdAutoJobs(runtime.NumCPU(), totalMemMB())))
	cmd.SysProcAttr = sessionAttr()
	cmd.ExtraFiles = []*os.File{lock}
	if f, err := os.Create(logPath); err == nil {
		cmd.Stdout, cmd.Stderr = f, f
		defer func() { _ = f.Close() }() // the child has its own copy
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// stdAutoMaybe decides and acts in dir (cache/stdauto): starts the run
// under the lock, or prints the hint and records it.
func stdAutoMaybe(root, dir, marker string, s stdAutoState, w io.Writer, logf func(string, ...any)) {
	action, reason := stdAutoDecide(s)
	logf("std auto: %s (%s)", map[string]string{"": "no run", "run": "run", "hint": "hint"}[action], reason)
	switch action {
	case "hint":
		_ = os.MkdirAll(dir, 0o755)
		fmt.Fprintf(w, "marmot: the cache has under 1 GB free, so the standard library is not compiled at -O 2 in the background. Raise MARMOT_CACHE_MAX_MB or run marmot install-std.\n")
		_ = WriteStdAutoMarker(marker, false)
	case "run":
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return
		}
		lock, err := os.OpenFile(filepath.Join(dir, "std.lock"), os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			return
		}
		defer func() { _ = lock.Close() }() // the child holds its own copy
		if !tryLock(lock) {
			logf("std auto: another run holds the lock")
			return
		}
		logPath := filepath.Join(dir, "std-auto.log")
		// "wait" from the start: a killed run (sleep, logout) then waits a
		// day; install-std writes "ok" when it ends well.
		_ = WriteStdAutoMarker(marker, false)
		if err := stdAutoStart(root, logPath, lock); err != nil {
			logf("std auto: %v", err)
			return
		}
		fmt.Fprintf(w, "marmot: compiling the standard library at -O 2 in the background (once per toolchain, a few minutes; log %s). MARMOT_STD_AUTO=0 turns this off.\n", logPath)
	}
}

// stdAuto runs after a dev build's tier 1 start (MARMOT_STD_AUTO=1 only).
func (b *build) stdAuto() {
	if os.Getenv(stdAutoEnv) != "1" || b.cfg.Root == "" {
		return
	}
	dir := stdAutoDir(b.cfg.Root)
	marker := StdAutoMarker(b.cfg.Root)
	s := stdAutoState{
		tier1:       b.tier1(),
		ci:          ciSet(os.Getenv),
		interactive: diag.IsTerminal(os.Stdout) || diag.IsTerminal(os.Stderr) || diag.Resolve(false, "never", os.Getenv, false).Agent != "",
		keyed:       keyedSwitchSet(os.Environ()),
		native:      b.goos == runtime.GOOS && b.goarch == runtime.GOARCH,
		unix:        runtime.GOOS != "windows",
		headroom:    -1,
		now:         time.Now(),
	}
	s.marker, s.waitSince = readStdAutoMarker(marker)
	if action, _ := stdAutoDecide(s); action == "run" {
		// Only now: the size walks the whole cache.
		if limit := rootdir.CacheCap(); limit > 0 {
			size, _ := CacheSize(b.cfg.Root)
			s.headroom = limit - size
		}
	}
	stdAutoMaybe(b.cfg.Root, dir, marker, s, b.cfg.Stderr, b.logf)
}
