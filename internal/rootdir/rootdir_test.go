package rootdir

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Trimming removes old cache files but never the sysroots, whose files
// keep the old times of the packages they come from.
func TestTrimKeepsSysroots(t *testing.T) {
	root := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	write := func(rel string, n int) string {
		p := filepath.Join(CacheDir(root), rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
		return p
	}
	obj := write("backend/a.o", 2<<20)
	hdr := write("sysroot/linux-arm64/usr/include/stdio.h", 2<<20)
	t.Setenv("MARMOT_CACHE_MAX_MB", "1")
	if _, _, err := TrimCache(root, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(obj); err == nil {
		t.Error("an old cache file over the cap stayed")
	}
	if _, err := os.Stat(hdr); err != nil {
		t.Error("trimming removed a sysroot file")
	}
}

// Trimming keeps the automatic install-std's marker (driver stdauto.go):
// without it every later build would start the run again.
func TestTrimKeepsStdAutoMarker(t *testing.T) {
	root := t.TempDir()
	obj := oldEntry(t, root, "backend/a.o", 2<<20)
	marker := oldEntry(t, root, "stdauto/std-x-linux-amd64", 8)
	t.Setenv("MARMOT_CACHE_MAX_MB", "1")
	if _, _, err := TrimCache(root, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(obj); err == nil {
		t.Error("an old cache file over the cap stayed")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("trimming removed the stdauto marker")
	}
}

// oldEntry writes a cache file of n bytes last used two days ago.
func oldEntry(t *testing.T, root, rel string, n int) string {
	t.Helper()
	p := filepath.Join(CacheDir(root), rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	return p
}

// A build looks up an old entry while another process trims: the trim has
// listed the entry as old and deletes it after the lookup said it exists,
// and the backend then cannot open it (fuzz 065834 seed 4251). With Use, the
// lookup waits for the trim, so a lookup that reports the entry finds it.
func TestUseDuringTrim(t *testing.T) {
	root := t.TempDir()
	p := oldEntry(t, root, "mlir/aa.mlir", 2<<20)
	oldEntry(t, root, "mlir/bb.mlir", 2<<20)
	t.Setenv("MARMOT_CACHE_MAX_MB", "1")
	found := make(chan bool, 1)
	trimHook = func() {
		go func() { found <- Use(root, p) }()
		select { // the old lookup ran here at once; Use waits for the lock
		case ok := <-found:
			found <- ok
		case <-time.After(300 * time.Millisecond):
		}
	}
	defer func() { trimHook = nil }()
	if _, _, err := TrimCache(root, true); err != nil {
		t.Fatal(err)
	}
	ok := <-found
	if _, err := os.Stat(p); ok && err != nil {
		t.Errorf("Use reported %s, and the trim deleted it after", p)
	}
}

// A trim keeps the files a running build has used since it started, even
// past minEntryAge, and drops them once the build ends.
func TestTrimKeepsFilesOfRunningBuilds(t *testing.T) {
	root := t.TempDir()
	end := BeginBuild(root)
	ents, err := os.ReadDir(filepath.Join(CacheDir(root), buildsDir))
	if err != nil || len(ents) != 1 {
		t.Fatalf("registration: %v %v", ents, err)
	}
	reg := filepath.Join(CacheDir(root), buildsDir, ents[0].Name())
	start := time.Now().Add(-3 * time.Hour) // a long build
	if err := os.Chtimes(reg, start, start); err != nil {
		t.Fatal(err)
	}
	used := oldEntry(t, root, "mlir/used.mlir", 2<<20)
	hour := time.Now().Add(-time.Hour) // used by the build, older than minEntryAge
	if err := os.Chtimes(used, hour, hour); err != nil {
		t.Fatal(err)
	}
	stale := oldEntry(t, root, "mlir/stale.mlir", 2<<20)
	t.Setenv("MARMOT_CACHE_MAX_MB", "1")
	if _, _, err := TrimCache(root, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(used); err != nil {
		t.Error("a trim deleted a file a running build used")
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("a trim kept a file from before the oldest running build")
	}
	end()
	if _, _, err := TrimCache(root, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(used); err == nil {
		t.Error("a trim kept the file after its build ended")
	}
}

// usedAt sets the use time of the cache file p to d ago.
func usedAt(t *testing.T, p string, d time.Duration) {
	t.Helper()
	at := time.Now().Add(-d)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

// With no running build, a trim over the cap removes files however recently
// they were used (before, every file of the last 10 minutes stayed, so
// builds in quick succession grew the cache past the cap). Only the tier 1
// spool, which the background runner reads, keeps its recent files.
func TestTrimRecentFilesWithoutBuilds(t *testing.T) {
	root := t.TempDir()
	a := oldEntry(t, root, "mlir/a.mlir", 2<<20)
	b := oldEntry(t, root, "obj/b.o", 2<<20)
	s := oldEntry(t, root, "tier1/s.mlir", 1<<10)
	for _, p := range []string{a, b, s} {
		usedAt(t, p, time.Minute)
	}
	t.Setenv("MARMOT_CACHE_MAX_MB", "1")
	if _, after, err := TrimCache(root, true); err != nil {
		t.Fatal(err)
	} else if after > 1<<20 {
		t.Errorf("after the trim the cache has %d bytes, over the 1 MB cap", after)
	}
	for _, p := range []string{a, b} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("a trim over the cap kept %s, used a minute ago, with no build running", filepath.Base(p))
		}
	}
	if _, err := os.Stat(s); err != nil {
		t.Error("a trim removed a tier 1 spool file of the last minute")
	}
}

// A registration whose build is gone (its file exists, nobody holds its
// lock) does not count, even when its pid is that of a live process (a
// reused pid), and the trim removes it.
func TestTrimDeadRegistration(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(CacheDir(root), buildsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	reg := filepath.Join(dir, fmt.Sprintf("%d-1-l", os.Getpid()))
	if err := os.WriteFile(reg, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	usedAt(t, reg, 3*time.Hour)
	e := oldEntry(t, root, "mlir/e.mlir", 2<<20)
	usedAt(t, e, time.Hour)
	t.Setenv("MARMOT_CACHE_MAX_MB", "1")
	if _, _, err := TrimCache(root, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e); err == nil {
		t.Error("a dead registration kept a file used after it")
	}
	if _, err := os.Stat(reg); err == nil {
		t.Error("the trim kept a dead registration")
	}
}

// The first trim of a new cache runs although a lookup (Use) has just made
// the lock file: the time of the last trim is the stamp's. Before, the new
// lock file counted as a trim, and the build that made the cache did not
// trim it.
func TestFirstTrimAfterUse(t *testing.T) {
	root := t.TempDir()
	e := oldEntry(t, root, "mlir/e.mlir", 2<<20)
	Use(root, e)
	usedAt(t, e, time.Hour)
	t.Setenv("MARMOT_CACHE_MAX_MB", "1")
	if before, after, err := TrimCache(root, false); err != nil {
		t.Fatal(err)
	} else if before == after {
		t.Errorf("the first trim of a new cache did nothing (%d bytes, cap 1 MB)", before)
	}
	// A second trim at once does not walk the cache (trimInterval).
	oldEntry(t, root, "mlir/f.mlir", 2<<20)
	if before, _, _ := TrimCache(root, false); before != 0 {
		t.Error("a trim right after a trim walked the cache")
	}
}

// The files of one cache entry go together: the backend's KEY.o and
// KEY.pcln (an object without its pc table fragment gave another
// executable than a clean build), an entry and its check file. A build
// touches them one after the other, so their times differ by a few
// milliseconds, and a goal that fell between them removed only the older
// file (arch TestCacheCorrupt release evict on darwin).
func TestTrimKeepsEntryGroups(t *testing.T) {
	root := t.TempDir()
	base := time.Now().Add(-48 * time.Hour)
	at := func(rel string, n int, ms int) string {
		p := oldEntry(t, root, rel, n)
		tm := base.Add(time.Duration(ms) * time.Millisecond)
		if err := os.Chtimes(p, tm, tm); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// Cap 1 MB, goal 0.8 MB, 1.25 MB in the cache: removing k1.o alone
	// reaches the goal.
	k1 := []string{at("backend/ab/k1.o", 450<<10, 0), at("backend/ab/k1.pcln", 10<<10, 7)}
	x := []string{at("mlir/x.mlir", 20<<10, 1), at("mlir/x.mlir.ck", 20, 8)}
	k2 := []string{at("backend/cd/k2.o", 700<<10, 1000), at("backend/cd/k2.pcln", 10<<10, 1007)}
	t.Setenv("MARMOT_CACHE_MAX_MB", "1")
	if _, _, err := TrimCache(root, true); err != nil {
		t.Fatal(err)
	}
	for _, group := range [][]string{k1, x, k2} {
		n := 0
		for _, p := range group {
			if _, err := os.Stat(p); err == nil {
				n++
			}
		}
		if n != 0 && n != len(group) {
			t.Errorf("trimming kept %d of the %d files of %s", n, len(group), filepath.Base(group[0]))
		}
	}
	if _, err := os.Stat(k2[0]); err != nil {
		t.Error("trimming removed the newest entry, which fits under the goal")
	}
}

// A tree with a manifest (cgo's generated files) is one cache entry: a
// build marks only its manifest (UseDir), and the trim keeps the whole
// tree for the running build. Before, the trim took its files one by one
// by their own old times, and the C compile that read them later failed.
func TestTrimKeepsUsedTree(t *testing.T) {
	root := t.TempDir()
	tree := func(key string, n int) string {
		dir := filepath.Join(CacheDir(root), "cgo", key)
		for _, f := range []string{"a.cgo2.c", "_cgo_gotypes.go", "done"} {
			oldEntry(t, root, filepath.Join("cgo", key, f), n)
		}
		if err := WriteManifest(dir); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-48 * time.Hour)
		if err := os.Chtimes(filepath.Join(dir, manifestName), old, old); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	used, unused := tree("k1", 200<<10), tree("k2", 200<<10)
	obj := oldEntry(t, root, "backend/ab/x.o", 600<<10)
	end := BeginBuild(root)
	defer end()
	time.Sleep(10 * time.Millisecond) // the use comes after the build's start
	if !UseDir(root, used) {
		t.Fatal("UseDir: the tree is missing")
	}
	t.Setenv("MARMOT_CACHE_MAX_MB", "1")
	if _, _, err := TrimCache(root, true); err != nil {
		t.Fatal(err)
	}
	if !DirOK(used) {
		t.Error("trimming removed files of a tree the running build uses")
	}
	if _, err := os.Stat(obj); err == nil {
		t.Error("an old cache file over the cap stayed")
	}
	ents, _ := os.ReadDir(unused)
	if len(ents) != 0 && len(ents) != 4 {
		t.Errorf("trimming kept %d of the 4 files of an unused tree", len(ents))
	}
}
