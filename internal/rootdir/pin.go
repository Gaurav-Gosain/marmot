package rootdir

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Pins. A build that reads a cache entry later (the backend opens cached
// MLIR modules by path) reads a pin of it instead: a hard link in a
// directory of the build's own under build/cache/.pins. A later remove,
// trim or rename over the entry by another build cannot reach the pin, so
// no build can fail because another one changed the cache under it. A
// pin dir is removed when its build ends; the trim removes the pin dirs
// of processes that are gone. Where a hard link fails, the pin is a copy.

const pinsDir = ".pins" // under the cache: one directory per running build

// Pins is the pin directory of one build.
type Pins struct {
	root     string
	once     sync.Once
	dir      string
	err      error
	mu       sync.Mutex
	sequence int
	// Counts by kind, for -v: link, copy, miss; New: entries this build
	// wrote and pinned (Keep).
	Links, Copies, Misses, New int
}

// NewPins returns the pins of a build of the repository at root. The
// directory is made at the first pin.
func NewPins(root string) *Pins { return &Pins{root: root} }

func (ps *Pins) mkdir() (string, error) {
	ps.once.Do(func() {
		base := filepath.Join(CacheDir(ps.root), pinsDir)
		ps.dir = filepath.Join(base, fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano()))
		ps.err = os.MkdirAll(ps.dir, 0o755)
	})
	return ps.dir, ps.err
}

// Pin looks up the cache entry p for a build that reads it later and
// returns the path of its pin, or false when p is not in the cache or
// cannot be pinned (a miss: the caller makes the entry again). The lookup
// touches p under the shared trim lock, as Use does. After damage, a hook
// for tests may change p once it is pinned.
func (ps *Pins) Pin(p string) (string, bool) {
	dir, err := ps.mkdir()
	if err != nil {
		ps.count(&ps.Misses)
		return "", false
	}
	if f, err := os.OpenFile(filepath.Join(CacheDir(ps.root), ".trim.lock"), os.O_RDWR|os.O_CREATE, 0o666); err == nil {
		defer func() { _ = f.Close() }() // the lock file holds nothing
		if lockShared(f) {
			defer unlockFile(f)
		}
	}
	Touch(p)
	dst, ok := ps.hold(p, dir, false)
	if !ok {
		return "", false
	}
	if PinHook != nil {
		PinHook(p)
	}
	return dst, true
}

// Keep pins the entry p that this build has just written, for a backend
// that reads it later: another build may remove or replace the entry
// before that, as with an entry it looked up. It returns false when p is
// gone already or cannot be pinned; the caller then keeps its own copy.
func (ps *Pins) Keep(p string) (string, bool) {
	dir, err := ps.mkdir()
	if err != nil {
		return "", false
	}
	dst, ok := ps.hold(p, dir, true)
	if !ok {
		return "", false
	}
	if PinHook != nil {
		PinHook(p)
	}
	return dst, true
}

// The backend may still be reading an earlier pin of the same entry.
// Reserve the basename for the first pin (the paired importer opens it
// by name). Give later lookups their own paths, even when the entry was
// replaced, and never rename a fallback copy over an existing pin.
func (ps *Pins) hold(p, dir string, fresh bool) (string, bool) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	dst := filepath.Join(dir, filepath.Base(p))
	linked := os.Link(p, dst) == nil
	if !linked {
		if _, err := os.Lstat(dst); !os.IsNotExist(err) {
			ps.sequence++
			dst = filepath.Join(dir, fmt.Sprintf(".%d-%s", ps.sequence, filepath.Base(p)))
			linked = os.Link(p, dst) == nil
		}
	}
	if !linked && copyFile(p, dst) != nil {
		if !fresh {
			ps.Misses++
		}
		return "", false
	}
	switch {
	case fresh:
		ps.New++
	case linked:
		ps.Links++
	default:
		ps.Copies++
	}
	return dst, true
}

func (ps *Pins) count(n *int) {
	ps.mu.Lock()
	*n++
	ps.mu.Unlock()
}

// Summary is the -v line of the pins of a build.
func (ps *Pins) Summary() string {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return fmt.Sprintf("cache pins: %d links, %d copies, %d misses, %d new", ps.Links, ps.Copies, ps.Misses, ps.New)
}

// End removes the pin directory.
func (ps *Pins) End() {
	if ps.dir != "" {
		_ = os.RemoveAll(ps.dir) // the trim removes what is left once the process is gone
	}
}

// PinHook, for tests, runs after each pin with the path of the entry.
var PinHook func(entry string)

// copyFile copies src to dst through a temporary file and a rename.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read only
	out, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(out.Name(), dst)
	}
	if err != nil {
		_ = os.Remove(out.Name()) // best effort: the temp file of a failed copy
	}
	return err
}

// sweepPins removes the pin dirs of processes that are gone.
func sweepPins(cache string) {
	dir := filepath.Join(cache, pinsDir)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		pid, _, _ := strings.Cut(e.Name(), "-")
		if n, err := strconv.Atoi(pid); err == nil && !processAlive(n) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name())) // stale: its build died
		}
	}
}
