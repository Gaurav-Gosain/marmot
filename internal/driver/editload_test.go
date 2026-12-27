package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type loadBarrier struct {
	mu   sync.Mutex
	log  bytes.Buffer
	edit func()
}

func (l *loadBarrier) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.edit != nil && bytes.Contains(p, []byte("ms loaded ")) {
		l.edit()
		l.edit = nil
	}
	return l.log.Write(p)
}

// Force the edit after Load has returned old syntax. A later executable
// lookup must not validate that syntax against the new source.
func TestEditAfterLoad(t *testing.T) {
	if testing.Short() || runtime.GOARCH != "amd64" {
		t.Skip("builds x86-64 executables")
	}
	inst := os.Getenv("MARMOT_ROOT")
	if inst == "" {
		inst, _ = filepath.Abs("../..")
	}
	if _, err := os.Stat(filepath.Join(inst, "build/bin/marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	for _, mode := range []string{"tier0", "worker", "full", "parse", "before"} {
		t.Run(mode, func(t *testing.T) {
			tier := "0"
			if mode == "worker" {
				tier = "1"
			}
			atRead := mode == "full" || mode == "parse" || mode == "before"
			t.Setenv("MARMOT_INCREMENTAL", "1")
			if mode == "full" {
				t.Setenv("MARMOT_INCREMENTAL", "0")
			}
			if mode == "parse" || mode == "before" {
				// Read g even if export data is available. Dependencies
				// finish loading before the importer reads main.go.
				t.Setenv("MARMOT_CHECK_ESC_TAGS", "1")
			}
			root, src := t.TempDir(), t.TempDir()
			privateRoot(t, inst, root)
			stamp := time.Now().Add(-time.Hour)
			write := func(name, text string) {
				file := filepath.Join(src, name)
				if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
					t.Error(err)
					return
				}
				if err := os.WriteFile(file, []byte(text), 0644); err != nil {
					t.Error(err)
					return
				}
				stamp = stamp.Add(time.Second)
				if err := os.Chtimes(file, stamp, stamp); err != nil {
					t.Error(err)
					return
				}
			}
			write("go.mod", "module example.com/edit\n\ngo 1.24\n")
			const main = "package main\nimport \"example.com/edit/g\"\nfunc main(){println(g.Value[int]())}\n"
			write("main.go", main)
			original := stamp
			value := func(v string) { write("g/g.go", "package g\n//go:noinline\nfunc Value[T any]() int {return "+v+"}\n") }
			value("1")
			exe := filepath.Join(t.TempDir(), "program")
			run := func(label, want string, edit func()) string {
				t.Helper()
				log := &loadBarrier{edit: edit}
				cfg := Config{Root: root, Dir: src, Output: exe, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm", Patterns: []string{"."}, Stderr: log, Verbose: true}
				if atRead && edit != nil {
					log.edit = nil
					var once sync.Once
					cfg.RecordInput = func(name string, _ []byte) {
						if name == filepath.Join(src, "g/g.go") {
							once.Do(edit)
						}
					}
				}
				if _, err := Build(cfg); err != nil {
					t.Fatalf("%v\n%s", err, log.log.String())
				}
				if atRead && edit != nil && !strings.Contains(log.log.String(), "source changed during loading") {
					t.Fatalf("expected a retry after a source read\n%s", log.log.String())
				}
				if log.edit != nil {
					t.Fatal("did not reach loader barrier")
				}
				out, err := exec.Command(exe).CombinedOutput()
				s := log.log.String()
				t.Logf("%s: %q, up to date: %t", label, strings.TrimSpace(string(out)), strings.Contains(s, "up to date ("))
				if err != nil || strings.TrimSpace(string(out)) != want {
					t.Errorf("%s: got %q, %v, want %s\n%s", label, out, err, want, s)
				}
				return s
			}
			cache := filepath.Join(root, "build", "cache")
			force := func() {
				names, err := filepath.Glob(filepath.Join(cache, "exe-*.files"))
				if err != nil || len(names) == 0 {
					t.Fatalf("no executable manifest: %v", err)
				}
				for _, name := range names {
					if err := os.Remove(name); err != nil {
						t.Fatal(err)
					}
				}
			}
			epoch := func() string {
				bs, err := os.ReadFile(filepath.Join(cache, "tier1", "epoch"))
				if tier == "1" && (err != nil || len(bs) == 0) {
					t.Fatalf("no worker epoch: %v", err)
				}
				return string(bs)
			}
			// Wait for the worker before the barrier. Use normal worker settings
			// for both the barrier and the immediately following build.
			t.Setenv("MARMOT_TIER1", tier)
			if tier == "1" {
				t.Setenv("MARMOT_TIER1", "sync")
			}
			run("warm", "1", nil)
			before := epoch()
			force()
			t.Setenv("MARMOT_TIER1", tier)
			want := "1"
			if atRead {
				want = "2"
			}
			s := run("barrier", want, func() {
				if mode == "before" {
					write("main.go", strings.Replace(main, "[int]()", "[int]()+1", 1))
				} else {
					value("2")
				}
			})
			if tier == "1" && (!strings.Contains(s, "tier 1 objects") || strings.Contains(s, " 0 tier 1 objects")) {
				t.Fatalf("no optimized hits\n%s", s)
			}
			if epoch() != before {
				t.Fatal("worker epoch changed before lookup")
			}
			if s := run("repeat", "2", nil); strings.Contains(s, "tier1: started") {
				// Wait for publication before testing the module cache and
				// the unchanged shortcut at the new epoch.
				tick := time.NewTicker(10 * time.Millisecond)
				defer tick.Stop()
				timeout := time.After(time.Minute)
				for {
					data, _ := os.ReadFile(filepath.Join(cache, "tier1", "epoch"))
					if len(data) != 0 && string(data) != before {
						break
					}
					select {
					case <-timeout:
						t.Fatal("the worker did not publish the edit")
					case <-tick.C:
					}
				}
			}
			force()
			run("modules", "2", nil)
			run("settled", "2", nil)
			if s := run("unchanged", "2", nil); !strings.Contains(s, "up to date (") {
				t.Errorf("missed fast path\n%s", s)
			}
			if mode == "before" {
				// Revisit the original source key after the changed load.
				stamp = original.Add(-time.Second)
				write("main.go", main)
				force()
				run("restore", "1", nil)
			}
		})
	}
}
