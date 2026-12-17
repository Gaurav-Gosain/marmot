package driver

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestCacheCorrupt damages the entries of one cache kind at a time, in
// five ways (cut in half, emptied, one byte flipped, zero-filled,
// removed), and builds again on the damaged cache. A damaged entry must read as a miss:
// the build succeeds and gives the executable of a clean build. A reader
// that trusts a damaged entry fails the case with "output differs"; one
// that cannot recover fails it with "build failed".
func TestCacheCorrupt(t *testing.T) {
	if testing.Short() || os.Getenv("MARMOT_TEST_SLOW") != "1" {
		t.Skip("builds a program about 120 times: set MARMOT_TEST_SLOW=1 to run it")
	}
	real, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	marmot := filepath.Join(real, "build", "bin", "marmot")
	if _, err := os.Stat(filepath.Join(real, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	if _, err := os.Stat(marmot); err != nil {
		t.Skip("no build/bin/marmot")
	}
	// A root of its own: links to everything of the real one except
	// build/cache, which each case gets as a copy of the warm cache.
	root := t.TempDir()
	link := func(from, to string) {
		ents, err := os.ReadDir(from)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ents {
			if e.Name() == "build" || (filepath.Base(from) == "build" && e.Name() == "cache") {
				continue
			}
			if err := os.Symlink(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	link(real, root)
	if err := os.MkdirAll(filepath.Join(root, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	link(filepath.Join(real, "build"), filepath.Join(root, "build"))
	cache := filepath.Join(root, "build", "cache")
	src := t.TempDir()
	files := map[string]string{
		"go.mod":  "module example.com/corrupt\n\ngo 1.24\n",
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\t\"strconv\"\n\n\t\"example.com/corrupt/a\"\n)\n\nfunc main() { fmt.Println(a.F(3), strconv.Itoa(404)) }\n",
		"a/a.go":  "package a\n\nimport \"example.com/corrupt/b\"\n\nfunc F(n int) int { return b.G(n) * 2 }\n",
		"b/b.go":  "package b\n\nimport \"strings\"\n\nfunc G(n int) int { return len(strings.Repeat(\"x\", n)) }\n",
	}
	for name, text := range files {
		p := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	build := func(out string, flags ...string) (string, error) {
		args := append(append([]string{"build"}, flags...), "-trimpath", "-o", out, ".")
		cmd := exec.Command(marmot, args...)
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "MARMOT_ROOT="+root, "MARMOT_TIER1=0", "MARMOT_DAEMON=0")
		b, err := cmd.CombinedOutput()
		return string(b), err
	}
	for _, mode := range []string{"dev", "release"} {
		t.Run(mode, func(t *testing.T) {
			var flags []string
			if mode == "release" {
				flags = []string{"-release"}
			}
			_ = os.RemoveAll(cache)
			corruptCases(t, cache, func(out string) (string, error) { return build(out, flags...) })
		})
		// Two builds that write the same entries at once: a clash
		// between them may only ever read as a miss.
		t.Run(mode+"/parallel", func(t *testing.T) {
			var flags []string
			if mode == "release" {
				flags = []string{"-release"}
			}
			_ = os.RemoveAll(cache)
			tmp := t.TempDir()
			outs := make([]string, 3)
			errs := make([]error, 3)
			var wg sync.WaitGroup
			for i := range 2 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					outs[i], errs[i] = build(filepath.Join(tmp, fmt.Sprint(i)), flags...)
				}()
			}
			wg.Wait()
			outs[2], errs[2] = build(filepath.Join(tmp, "2"), flags...)
			var first []byte
			for i := range 3 {
				if errs[i] != nil {
					t.Fatalf("build %d: %v\n%s", i, errs[i], lastLines(outs[i], 6))
				}
				b, err := os.ReadFile(filepath.Join(tmp, fmt.Sprint(i)))
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					first = b
				} else if !bytes.Equal(b, first) {
					t.Errorf("build %d gives another executable than build 0", i)
				}
			}
		})
	}
}

// corruptCases fills cache with a clean build, then runs the damage cases
// of TestCacheCorrupt on copies of it.
func corruptCases(t *testing.T, cache string, build func(out string) (string, error)) {
	tmp := t.TempDir()
	// The clean build fills the cache; its executable is the reference.
	ref := filepath.Join(tmp, "ref")
	if out, err := build(ref); err != nil {
		t.Fatalf("clean build: %v\n%s", err, out)
	}
	want, err := os.ReadFile(ref)
	if err != nil {
		t.Fatal(err)
	}
	warm := filepath.Join(tmp, "warm")
	if err := os.Rename(cache, warm); err != nil {
		t.Fatal(err)
	}
	var all []string
	_ = filepath.WalkDir(warm, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			rel, _ := filepath.Rel(warm, p)
			all = append(all, filepath.ToSlash(rel))
		}
		return nil
	})
	base := func(rel string) string { return rel[strings.LastIndex(rel, "/")+1:] }
	// backend matches entries of the backend's cache (-cache-dir
	// build/cache/backend) with one of the suffixes.
	backend := func(r string, sufs ...string) bool {
		if !strings.HasPrefix(r, "backend/") {
			return false
		}
		for _, s := range sufs {
			if strings.HasSuffix(r, s) {
				return true
			}
		}
		return false
	}
	type kind struct {
		name  string
		match func(rel string) bool
		// drop matches entries removed in each case, so that the build
		// reads the damaged ones instead of an entry made from them.
		drop func(rel string) bool
	}
	none := func(string) bool { return false }
	objects := func(r string) bool { return backend(r, ".o", ".pcln", ".bc") }
	kinds := []kind{
		{"mlir module", func(r string) bool { return strings.HasPrefix(r, "mlir/") }, none},
		{"mlir module, backend entries dropped", func(r string) bool { return strings.HasPrefix(r, "mlir/") },
			func(r string) bool { return backend(r, "") }},
		{"types export", func(r string) bool { return strings.HasPrefix(r, "types/") && strings.HasSuffix(r, ".export") }, none},
		{"types meta", func(r string) bool {
			return strings.HasPrefix(r, "types/") && strings.Count(r, "/") == 1 && strings.HasSuffix(r, ".json")
		}, none},
		{"escape tags", func(r string) bool { return strings.HasPrefix(r, "types/esc/") }, none},
		{"file hashes", func(r string) bool { return strings.HasPrefix(r, "filehash/") }, none},
		{"source stamps", func(r string) bool { return strings.HasPrefix(base(r), "srcstamp-") }, none},
		{"executables", func(r string) bool { return strings.HasPrefix(base(r), "exe-") }, none},
		{"tool versions", func(r string) bool {
			return strings.HasPrefix(base(r), "clang-version-") || strings.HasPrefix(base(r), "llvm-version-")
		}, none},
		{"link templates", func(r string) bool { return strings.HasPrefix(base(r), "ld-") && strings.HasSuffix(r, ".json") }, none},
	}
	for _, suf := range []string{".o", ".pcln", ".sum", ".sumnh", ".decls", ".esc", ".bc", ".parts", ".t0parts"} {
		kinds = append(kinds, kind{"backend " + suf, func(r string) bool { return backend(r, suf) }, none})
	}
	// Summaries, declarations, escape bits and part lists steer code
	// generation only when the backend compiles again.
	for _, suf := range []string{".sum", ".sumnh", ".decls", ".esc", ".parts", ".t0parts"} {
		kinds = append(kinds, kind{"backend " + suf + ", objects dropped", func(r string) bool { return backend(r, suf) }, objects})
	}
	damages := []struct {
		name string
		do   func([]byte) []byte
	}{
		{"cut in half", func(b []byte) []byte { return b[:len(b)/2] }},
		{"emptied", func([]byte) []byte { return nil }},
		{"one byte flipped", func(b []byte) []byte {
			c := bytes.Clone(b)
			if len(c) > 0 {
				c[len(c)/2] ^= 0xff
			}
			return c
		}},
		{"zero-filled", func(b []byte) []byte { return make([]byte, len(b)) }},
		// What the backend's eviction does: it removes the least recently
		// used files one at a time, so it can take one file of a pair
		// (an object's .pcln, written just before the .o) and keep the
		// other.
		{"removed", nil},
	}
	n := 0
	for _, k := range kinds {
		var hit []string
		for _, rel := range all {
			if k.match(rel) {
				hit = append(hit, rel)
			}
		}
		if len(hit) == 0 {
			t.Logf("%s: no entries in this build", k.name)
			continue
		}
		for _, d := range damages {
			n++
			if err := os.RemoveAll(cache); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command("cp", "-a", warm, cache).CombinedOutput(); err != nil {
				t.Fatalf("copy the warm cache: %v\n%s", err, out)
			}
			for _, rel := range hit {
				p := filepath.Join(cache, filepath.FromSlash(rel))
				if d.do == nil {
					if err := os.Remove(p); err != nil {
						t.Fatal(err)
					}
					continue
				}
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, d.do(b), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			// The cached executable answers a build with the same inputs
			// before any other entry is read: drop it, so that the build
			// reads the damaged entries.
			if k.name != "executables" {
				for _, rel := range all {
					if strings.HasPrefix(base(rel), "exe-") || (k.drop(rel) && !k.match(rel)) {
						_ = os.Remove(filepath.Join(cache, filepath.FromSlash(rel)))
					}
				}
			}
			exe := filepath.Join(tmp, fmt.Sprintf("case%d", n))
			out, err := build(exe)
			got, _ := os.ReadFile(exe)
			switch {
			case err != nil:
				t.Errorf("%s (%d entries), %s: build failed: %v\n%s", k.name, len(hit), d.name, err, lastLines(out, 6))
			case !bytes.Equal(got, want):
				t.Errorf("%s (%d entries), %s: output differs from a clean build", k.name, len(hit), d.name)
			default:
				t.Logf("%s (%d entries), %s: ok", k.name, len(hit), d.name)
			}
			_ = os.Remove(exe)
		}
	}
	evictCase(t, cache, warm, all, want, build)
}

// evictCase runs the backend's eviction on a copy of the warm cache, with
// a size limit of half the backend entries: the keys it keeps must keep
// all their files (an object without its .pcln gave another executable),
// and a build on what is left must give the executable of a clean build.
func evictCase(t *testing.T, cache, warm string, all []string, want []byte, build func(out string) (string, error)) {
	tmp := t.TempDir()
	key := func(rel string) string {
		name := rel[strings.LastIndex(rel, "/")+1:]
		k, _, _ := strings.Cut(name, ".")
		return k
	}
	var size int64
	before := map[string][]string{} // backend key -> its files
	for _, rel := range all {
		if strings.HasPrefix(rel, "backend/") && strings.Count(rel, "/") == 2 {
			st, err := os.Stat(filepath.Join(warm, filepath.FromSlash(rel)))
			if err != nil {
				t.Fatal(err)
			}
			size += st.Size()
			before[key(rel)] = append(before[key(rel)], rel)
		}
	}
	limit := size / 2 >> 20
	if limit < 1 {
		t.Logf("evict: the backend entries take %d bytes, too few for a limit in MB", size)
		return
	}
	if err := os.RemoveAll(cache); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-a", warm, cache).CombinedOutput(); err != nil {
		t.Fatalf("copy the warm cache: %v\n%s", err, out)
	}
	for _, rel := range all {
		if strings.HasPrefix(rel[strings.LastIndex(rel, "/")+1:], "exe-") {
			_ = os.Remove(filepath.Join(cache, filepath.FromSlash(rel)))
		}
	}
	t.Setenv("MARMOT_CACHE_MAX_MB", fmt.Sprint(limit))
	exe := filepath.Join(tmp, "evict1")
	if out, err := build(exe); err != nil {
		t.Fatalf("evict: the build that evicts failed: %v\n%s", err, lastLines(out, 6))
	}
	after := map[string]map[string]bool{}
	_ = filepath.WalkDir(filepath.Join(cache, "backend"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			rel, _ := filepath.Rel(cache, p)
			rel = filepath.ToSlash(rel)
			if after[key(rel)] == nil {
				after[key(rel)] = map[string]bool{}
			}
			after[key(rel)][rel] = true
		}
		return nil
	})
	kept, half := 0, 0
	for k, files := range before {
		if after[k] == nil {
			continue
		}
		kept++
		for _, rel := range files {
			if !after[k][rel] {
				half++
				t.Errorf("evict: key %s keeps some files but not %s", k, rel)
			}
		}
	}
	t.Logf("evict: limit %d MB, %d of %d backend keys kept, %d half kept", limit, kept, len(before), half)
	if kept == len(before) {
		t.Errorf("evict: a limit of %d MB evicted nothing", limit)
	}
	t.Setenv("MARMOT_CACHE_MAX_MB", "")
	for _, rel := range all {
		if strings.HasPrefix(rel[strings.LastIndex(rel, "/")+1:], "exe-") {
			_ = os.Remove(filepath.Join(cache, filepath.FromSlash(rel)))
		}
	}
	exe2 := filepath.Join(tmp, "evict2")
	out, err := build(exe2)
	got, _ := os.ReadFile(exe2)
	switch {
	case err != nil:
		t.Errorf("evict: build failed: %v\n%s", err, lastLines(out, 6))
	case !bytes.Equal(got, want):
		t.Errorf("evict: output differs from a clean build")
	default:
		t.Logf("evict: ok")
	}
}
