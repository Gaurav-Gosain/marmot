package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// The MLIR file key omits import escape tags. Writers on opposite sides
// of a dependency edit can publish different bytes under that key.
func TestSaveModulePin(t *testing.T) {
	root := t.TempDir()
	writer := func(tags string) *build {
		b := &build{cfg: Config{Root: root, Emit: "exe"}, pins: rootdir.NewPins(root), work: t.TempDir(), tagKeys: []string{tags}}
		t.Cleanup(b.pins.End)
		return b
	}
	a, b := writer("new"), writer("old")
	const key = "main"
	p := filepath.Join(root, "build", "cache", "mlir", key+".mlir")
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	const body = "module { llvm.func @new() }\n"
	ck, err := writeModuleFileChecked(p, []byte(escHeader+a.escSum(0)+"\n"), [][]byte{[]byte(body)})
	if err != nil {
		t.Fatal(err)
	}
	if err := rootdir.WriteCheck(p, ck); err != nil {
		t.Fatal(err)
	}
	// Pause A between publication and Keep. B replaces both files.
	old := b.saveModule(key, b.escSum(0), [][]byte{[]byte("module { llvm.func @old() }\n")})
	if old == "" || !rootdir.MatchesCheck(old, p+".ck") || rootdir.MatchesCheckValue(old, ck) {
		t.Fatal("second writer did not replace the module and check")
	}
	if q := a.pinSavedModule(p, ck); q != "" {
		t.Fatalf("first writer accepted another writer's module %q", q)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if q := a.pinSavedModule(p, ck); q != "" {
		t.Fatal("accepted removed entry")
	}
	if !rootdir.MatchesCheck(old, p+".ck") {
		t.Fatal("second writer lost its pin")
	}
	// Failure to pin sends a private file to the backend. Neither the
	// object cache nor the worker may trust the original job key for it.
	if err := os.Mkdir(p, 0755); err != nil {
		t.Fatal(err)
	}
	// MkdirTemp can preserve a trailing dot in TMPDIR. Joining a
	// module name cleans the path before the batch job sees it.
	t.Setenv("TMPDIR", t.TempDir()+"/.")
	work, err := newWorkDir()
	if err != nil {
		t.Fatal(err)
	}
	a.work = work
	jobs, err := os.CreateTemp(work, "jobs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = jobs.Close() })
	a.stream = &backendStream{work: work, in: jobs}
	m := codegen.Module{Text: new(codegen.Text), InstanceKey: "instances-pair"}
	m.Text.Prepend(body)
	if err := a.spill(0, &m, true, []string{key}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(m.Path); err != nil || string(data) != body || filepath.Dir(m.Path) != filepath.Clean(a.work) {
		t.Fatalf("private copy: %q %v", data, err)
	}
	if data, err := os.ReadFile(jobs.Name()); err != nil || string(data) != m.Path+" "+a.stream.objs[0]+"\n" {
		t.Errorf("private stream job: %q, %v", data, err)
	}
	if k := a.moduleJobKey(0, key, &m); k != "" {
		t.Errorf("private job has cache key %q", k)
	}
}

// TestWorkDirLink: the parent of TMPDIR=link/.. is the parent of the
// link's target. The work directory must have the path of the directory
// that was made, or its removal goes elsewhere.
func TestWorkDirLink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(filepath.Join(real, "sub"), link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", link+"/..")
	work, err := newWorkDir()
	if err != nil {
		t.Fatal(err)
	}
	if work != filepath.Clean(work) {
		t.Errorf("work directory %q is not clean", work)
	}
	if err := markWorkDir(work, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := filepath.Glob(filepath.Join(real, workPrefix+"*", ".pid")); len(got) != 1 {
		t.Errorf("no work directory in %s: %v", real, got)
	}
	if err := os.RemoveAll(work); err != nil {
		t.Fatal(err)
	}
	if got, _ := filepath.Glob(filepath.Join(real, workPrefix+"*")); len(got) != 0 {
		t.Errorf("the work directory stayed: %v", got)
	}
	// The system does not find missing/.. either.
	t.Setenv("TMPDIR", filepath.Join(dir, "real")+"/missing/..")
	if work, err := newWorkDir(); err == nil {
		t.Errorf("made %s for a TMPDIR that does not exist", work)
	}
	t.Chdir(real)
	t.Setenv("TMPDIR", ".")
	if work, err = newWorkDir(); err != nil || work != filepath.Clean(work) {
		t.Errorf("TMPDIR=.: %q, %v", work, err)
	}
	b := &build{cfg: Config{Root: dir}, work: work, tagKeys: []string{""}}
	if k := b.moduleJobKey(0, "key", &codegen.Module{Path: filepath.Join(work, "m000.mlir")}); k != "" {
		t.Errorf("TMPDIR=.: a private module has the backend key %q", k)
	}
}

// Concurrent saves may lose a race and spill privately. A successful
// save must still name its own bytes after every other rename and trim.
func TestSaveModuleWriters(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MARMOT_CACHE_MAX_MB", "1")
	start := make(chan struct{})
	var wg sync.WaitGroup
	const n = 8
	padding := strings.Repeat(" ", 1<<20)
	var paths [n]string
	var bodies [n]string
	for i := range paths {
		b := &build{cfg: Config{Root: root}, pins: rootdir.NewPins(root)}
		t.Cleanup(b.pins.End)
		bodies[i] = fmt.Sprintf("module { llvm.func @f%d() }\n", i) + padding
		wg.Go(func() {
			<-start
			paths[i] = b.saveModule("same", "", [][]byte{[]byte(bodies[i])})
		})
	}
	close(start)
	wg.Wait()
	if _, _, err := rootdir.TrimCache(root, true); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "build", "cache", "mlir", "same.mlir")
	for _, name := range []string{path, path + ".ck"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("trim did not evict %s: %v", name, err)
		}
	}
	var successes int
	for i, p := range paths {
		if p != "" {
			successes++
			if data, err := os.ReadFile(p); err != nil || string(data) != bodies[i] {
				t.Errorf("writer %d got the wrong bytes (%d): %v", i, len(data), err)
			}
		}
	}
	if successes == 0 {
		t.Fatal("no writer kept the last publication")
	}
}
