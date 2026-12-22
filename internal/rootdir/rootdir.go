// Package rootdir finds the marmot repository root and keeps its build
// cache under the size cap. It is small so that tools other than the
// compiler (marmot-check) can use it without linking the compiler.
package rootdir

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Find locates the marmot repository root: $MARMOT_ROOT, else three
// levels above the executable (build/bin/marmot) when that directory has
// lib/src.
func Find() (string, error) {
	if r := os.Getenv("MARMOT_ROOT"); r != "" {
		return r, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	root := filepath.Dir(filepath.Dir(filepath.Dir(exe))) // build/bin/marmot
	if _, err := os.Stat(filepath.Join(root, "lib", "src")); err == nil {
		return root, nil
	}
	return "", fmt.Errorf("cannot find the marmot root; set MARMOT_ROOT")
}

// Dir is Find's root, or "" when none is found.
func Dir() string {
	r, err := Find()
	if err != nil {
		return ""
	}
	return r
}

// Cache size cap. Everything under build/cache (the MLIR
// cache, cached executables, link templates and the backend's object
// cache) shares one cap, MARMOT_CACHE_MAX_MB (default DefaultCacheMB; 0 means
// no cap). Hits touch their entry; after a build, when the cache is over the
// cap, the least recently used entries are deleted until it is under 80%
// of the cap; the files of one entry go together (entryGroups). One
// process trims at a time (exclusive flock on build/cache/.trim.lock), at
// most once per trimInterval unless forced.
//
// A trim must not delete an entry that a running build has looked up and
// reads later (the backend opens cached MLIR files by path). Builds look
// entries up with Use, which touches the entry under a shared lock on the
// same file, so no trim runs between the lookup and the touch. A trim keeps
// every file used since the start of the oldest running build (BeginBuild
// registers builds in build/cache/.builds and holds an flock on the
// registration while the build runs), so a build keeps what it looked up.
// The tier 1 spool, which the background runner reads and which no build
// registration covers, keeps the files of the last minEntryAge. Before, every
// file of the last minEntryAge stayed, so builds in quick succession grew
// the cache past the cap without bound (12 GB under a 4 GB cap in 6 test
// builds of one program).

// DefaultCacheMB is the cache cap when MARMOT_CACHE_MAX_MB is unset.
const DefaultCacheMB = 4096

const (
	minEntryAge  = 10 * time.Minute // the tier 1 spool only
	trimInterval = 30 * time.Second
	buildsDir    = ".builds" // under the cache: one file per running build
	// legacyBuildAge bounds a registration without a lock (from a marmot
	// before the locks): it counts while its pid lives, for at most this
	// long, as a reused pid would keep it for good.
	legacyBuildAge = 6 * time.Hour
)

// trimHook, for tests, runs in TrimCache between listing the entries and
// deleting them.
var trimHook func()

// Use looks up the cache entry p of the repository at root for a build
// that reads it later: it touches p and reports whether p exists, under a
// shared lock on the trim lock, so that a trim, which holds it exclusively,
// either finishes before (and p is gone) or starts after and sees p as just
// used.
func Use(root, p string) bool {
	if f, err := os.OpenFile(filepath.Join(CacheDir(root), ".trim.lock"), os.O_RDWR|os.O_CREATE, 0o666); err == nil {
		defer func() { _ = f.Close() }() // the lock file holds nothing
		if lockShared(f) {
			defer unlockFile(f)
		}
	}
	Touch(p)
	_, err := os.Stat(p)
	return err == nil
}

// UseDir is Use for a directory cache entry with a manifest (DirOK): it
// marks the manifest, and a trim takes the files of a tree with a manifest
// as one entry (entryGroups), so the whole tree stays. The manifest's time
// may grow: it only has to be newer than the times it records.
func UseDir(root, dir string) bool {
	return Use(root, filepath.Join(dir, manifestName))
}

// BeginBuild registers a running build of the repository at root, so that
// trims keep the cache files it uses for as long as it runs; the returned
// function ends the registration. The build holds an flock on its
// registration file (name PID-NS-l): a trim counts the registration while
// the lock is held, so a build that died leaves nothing that counts, even
// when its pid is reused.
func BeginBuild(root string) func() {
	dir := filepath.Join(CacheDir(root), buildsDir)
	if os.MkdirAll(dir, 0o755) != nil {
		return func() {}
	}
	name := fmt.Sprintf("%d-%d-l", os.Getpid(), time.Now().UnixNano())
	p, tmp := filepath.Join(dir, name), filepath.Join(dir, ".new-"+name)
	f, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return func() {}
	}
	// Locked before it has its name, so a trim never sees it unlocked.
	if !lockFile(f, true) || os.Rename(tmp, p) != nil {
		_ = os.Remove(tmp)
		_ = f.Close()
		return func() {}
	}
	return func() {
		_ = os.Remove(p) // first: a trim then never opens a file whose lock is gone
		_ = f.Close()    // releases the lock
	}
}

// liveBuild reports whether the registration p (base name name) is of a
// running build, and removes it when not.
func liveBuild(p, name string, mod time.Time) bool {
	pid, rest, _ := strings.Cut(name, "-")
	n, err := strconv.Atoi(pid)
	if err != nil {
		return false // not a registration (a .new- file being made)
	}
	live := false
	if strings.HasSuffix(rest, "-l") {
		if f, err := os.Open(p); err == nil {
			live = lockHeld(f)
			_ = f.Close()
		}
	} else {
		live = processAlive(n) && time.Since(mod) < legacyBuildAge
	}
	if !live {
		_ = os.Remove(p) // stale: its build died
	}
	return live
}

// oldestBuild is the start of the oldest running build registered in the
// cache dir. It removes the files of builds whose process is gone.
func oldestBuild(dir string) (time.Time, bool) {
	dir = filepath.Join(dir, buildsDir)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return time.Time{}, false
	}
	var oldest time.Time
	found := false
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			continue
		}
		if !liveBuild(filepath.Join(dir, e.Name()), e.Name(), info.ModTime()) {
			continue
		}
		if !found || info.ModTime().Before(oldest) {
			oldest, found = info.ModTime(), true
		}
	}
	return oldest, found
}

// CacheCap is the cap in bytes, 0 for none.
func CacheCap() int64 {
	if v, err := strconv.ParseInt(os.Getenv("MARMOT_CACHE_MAX_MB"), 10, 64); err == nil && v >= 0 {
		return v << 20
	}
	return DefaultCacheMB << 20
}

// CacheDir is the cache directory of the repository at root.
func CacheDir(root string) string { return filepath.Join(root, "build", "cache") }

// Touch marks a cache entry as used now.
func Touch(p string) {
	now := time.Now()
	_ = os.Chtimes(p, now, now) // a missed mark only lets the entry age out sooner
}

type cacheEntry struct {
	path string
	size int64
	mod  time.Time
}

// cacheEntries lists the files under the cache directory.
func cacheEntries(dir string) ([]cacheEntry, int64) {
	var out []cacheEntry
	var total int64
	// The callback skips what it cannot read, so the walk cannot fail.
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p == filepath.Join(dir, buildsDir) {
				return filepath.SkipDir // registrations of running builds, not entries
			}
			if p == filepath.Join(dir, pinsDir) {
				return filepath.SkipDir // links to entries (pin.go): a trim of a pin frees nothing
			}
			if p == filepath.Join(dir, "stdauto") {
				// The automatic install-std's marker and lock (driver
				// stdauto.go): small old files that would go first, and
				// without the marker every build starts the run again.
				return filepath.SkipDir
			}
			if p == filepath.Join(dir, "sysroot") {
				// Installed by marmot sysroot add, not a cache: its files
				// keep the packages' old times and would go first.
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".trim") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		out = append(out, cacheEntry{p, info.Size(), info.ModTime()})
		total += info.Size()
		return nil
	})
	return out, total
}

// TrimCache trims the cache of the repository at root to its cap. Without
// force it returns at once if another process is trimming or a trim ran in
// the last trimInterval. It returns the cache size before and after.
func TrimCache(root string, force bool) (before, after int64, err error) {
	dir := CacheDir(root)
	limit := CacheCap()
	if limit == 0 && !force {
		return 0, 0, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, 0, err
	}
	lockPath, stampPath := filepath.Join(dir, ".trim.lock"), filepath.Join(dir, ".trim.stamp")
	// The time of the last trim is the stamp's, not the lock file's: Use
	// creates the lock file, and its new time made the first trim of a new
	// cache wait trimInterval.
	if !force {
		if info, err := os.Stat(stampPath); err == nil && time.Since(info.ModTime()) < trimInterval {
			return 0, 0, nil
		}
	}
	lf, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o666)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = lf.Close() }() // the lock file holds nothing
	if !lockFile(lf, !force) {
		return 0, 0, nil
	}
	defer unlockFile(lf) // closing the file releases it anyway
	if err := os.WriteFile(stampPath, nil, 0o644); err != nil {
		return 0, 0, err
	}
	sweepPins(dir)
	entries, total := cacheEntries(dir)
	before, after = total, total
	if limit == 0 || total <= limit {
		return before, after, nil
	}
	groups := entryGroups(dir, entries)
	sort.Slice(groups, func(i, j int) bool { return groups[i].mod.Before(groups[j].mod) })
	goal := limit / 10 * 8
	now := time.Now()
	keep := now // files used since then stay: since the oldest running build
	if t, ok := oldestBuild(dir); ok {
		keep = t
	}
	spool, spoolKeep := filepath.Join(dir, "tier1")+string(filepath.Separator), now.Add(-minEntryAge)
	if trimHook != nil {
		trimHook()
	}
	for _, g := range groups {
		if after <= goal {
			break
		}
		if !g.mod.Before(keep) {
			break // sorted: everything after is newer
		}
		if strings.HasPrefix(g.files[0].path, spool) && !g.mod.Before(spoolKeep) {
			continue // the background runner may not have read it yet
		}
		for _, e := range g.files {
			if os.Remove(e.path) == nil {
				after -= e.size
			}
		}
	}
	return before, after, nil
}

// entryGroup is the files of one cache entry, which a trim removes
// together; mod is the newest of their times.
type entryGroup struct {
	files []cacheEntry
	mod   time.Time
}

// entryGroups groups the cache files by entry: the backend's files of one
// key (backend/XX/KEY.o, KEY.pcln, KEY.t0parts, ...: an object without its
// pc table fragment gave another executable than a clean build), and an
// entry with its check file (P and P.ck), and the files of a tree with a
// manifest (cgo's generated files, build/cache/cgo/KEY): a build marks
// only its manifest (UseDir), and a trim that left part of the tree made
// the next build generate it again. A build touches the files of an
// entry one after the other, so their times differ by a little, and a trim
// that went file by file could stop between them.
func entryGroups(dir string, entries []cacheEntry) []entryGroup {
	backend := filepath.Join(dir, "backend") + string(filepath.Separator)
	trees := map[string]bool{} // directories with a manifest
	for _, e := range entries {
		if filepath.Base(e.path) == manifestName {
			trees[filepath.Dir(e.path)] = true
		}
	}
	tree := func(p string) (string, bool) {
		for d := filepath.Dir(p); len(d) > len(dir); d = filepath.Dir(d) {
			if trees[d] {
				return d, true
			}
		}
		return "", false
	}
	index := map[string]int{}
	var out []entryGroup
	for _, e := range entries {
		key := strings.TrimSuffix(e.path, ".ck")
		if t, ok := tree(e.path); ok {
			key = t + string(filepath.Separator)
		} else if strings.HasPrefix(e.path, backend) {
			d, name := filepath.Split(e.path)
			k, _, _ := strings.Cut(name, ".")
			key = d + k
		}
		i, ok := index[key]
		if !ok {
			i = len(out)
			index[key] = i
			out = append(out, entryGroup{})
		}
		out[i].files = append(out[i].files, e)
		if e.mod.After(out[i].mod) {
			out[i].mod = e.mod
		}
	}
	return out
}

// CleanCache removes the whole cache.
func CleanCache(root string) error {
	return os.RemoveAll(CacheDir(root))
}

// CacheSize reports the size and file count of the cache.
func CacheSize(root string) (int64, int) {
	e, total := cacheEntries(CacheDir(root))
	return total, len(e)
}
