package driver

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// A build reads files under build/cache by path (link inputs, scripts,
// templates). Another process may trim the cache at any time, and a trim
// keeps only what was used since the oldest running build started: a file
// that a build checks once and reads later, without rootdir.Use, is fair
// game in between. verify2 saw "ld.lld: cannot find linker script
// build/cache/noptr.ld" twice under a 512 MB cap.
//
// The test builds a program twice in a root of its own. Before the second
// build every cache file is made an hour old; right before that build's
// link a trim runs with a 1 MB cap, which removes every file the build has
// not used. The build must still link, and give the executable of the
// first build. The files the trim removed are logged: those the build
// reads after the link starts are the bug class.
func TestTrimDuringLink(t *testing.T) {
	// One tier: the bytes compare below holds only when every object of
	// both builds comes from the backend. With tier 1 on (the darwin
	// default), the second build rebuilds the trimmed objects in another
	// tier and links other bytes.
	t.Setenv("MARMOT_TIER1", "0")
	real, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(real, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	// A root of its own: links to everything of the real one but
	// build/cache, which the trims below may empty.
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
	src := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":  "module example.com/trimrace\n\ngo 1.24\n",
		"main.go": "package main\n\nimport \"fmt\"\n\nvar table [64]int\n\nfunc main() {\n\tfor i := range table {\n\t\ttable[i] = i * i\n\t}\n\tfmt.Println(table[7])\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cache := rootdir.CacheDir(root)
	list := func() map[string]bool {
		m := map[string]bool{}
		_ = filepath.WalkDir(cache, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				rel, _ := filepath.Rel(cache, p)
				m[filepath.ToSlash(rel)] = true
			}
			return nil
		})
		return m
	}
	for _, mode := range []string{"dev", "release"} {
		t.Run(mode, func(t *testing.T) {
			_ = os.RemoveAll(cache)
			build := func(out string) error {
				cfg := Config{Root: root, Dir: src, Output: out, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
					Patterns: []string{"."}, Stderr: os.Stderr, TrimPath: true}
				if mode == "release" {
					cfg.OptLevel, cfg.Dialect, cfg.Release = "3", "go", true
				}
				_, err := Build(cfg)
				return err
			}
			dir := t.TempDir()
			first := filepath.Join(dir, "first")
			if err := build(first); err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(first)
			if err != nil {
				t.Fatal(err)
			}
			// The second build must link: without its cached executable.
			old := time.Now().Add(-time.Hour)
			for rel := range list() {
				p := filepath.Join(cache, filepath.FromSlash(rel))
				if strings.HasPrefix(filepath.Base(rel), "exe-") {
					_ = os.Remove(p)
					continue
				}
				_ = os.Chtimes(p, old, old)
			}
			var removed []string
			ran := false
			testBeforeLink = func(string) {
				ran = true
				// One build runs at a time here. (The driver may name the
				// root by another path than t.TempDir's: a check of r
				// skipped every trim.)
				// A cache over the cap: 2 MB of ballast with a time in the
				// future, which the trim never removes, so it removes every
				// file older than the start of this build.
				ballast := filepath.Join(cache, "ballast")
				if err := os.WriteFile(ballast, make([]byte, 2<<20), 0o644); err != nil {
					t.Fatal(err)
				}
				future := time.Now().Add(time.Hour)
				_ = os.Chtimes(ballast, future, future)
				defer func() { _ = os.Remove(ballast) }()
				before := list()
				capMB, had := os.LookupEnv("MARMOT_CACHE_MAX_MB")
				_ = os.Setenv("MARMOT_CACHE_MAX_MB", "1")
				_, _, err := rootdir.TrimCache(root, true)
				if had {
					_ = os.Setenv("MARMOT_CACHE_MAX_MB", capMB)
				} else {
					_ = os.Unsetenv("MARMOT_CACHE_MAX_MB")
				}
				if err != nil {
					t.Errorf("trim: %v", err)
				}
				after := list()
				if !after["ballast"] {
					t.Error("the trim removed the ballast")
				}
				for rel := range before {
					if !after[rel] {
						removed = append(removed, rel)
					}
				}
			}
			defer func() { testBeforeLink = nil }()
			second := filepath.Join(dir, "second")
			err = build(second)
			testBeforeLink = nil
			if !ran {
				t.Fatal("the second build did not link: the trim did not run")
			}
			sort.Strings(removed)
			t.Logf("the trim before the link removed %d files: %s", len(removed), strings.Join(removed, " "))
			if err != nil {
				t.Fatalf("a trim right before the link broke the build: %v", err)
			}
			got, err := os.ReadFile(second)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Error("a trim right before the link gave another executable")
			}
		})
	}
}
