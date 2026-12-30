package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A build without a change never waits for the objects of background tier 1:
// after a round it copies the executable it has and a second process links
// the better one, which a later build copies. Bug class: the first build
// after a round loaded, checked and linked the whole program again (7 s of
// CPU for tuios, with nothing changed). An edit still gives a new program,
// also while the background link runs.
func TestRelinkInBackground(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program and runs tier 1")
	}
	inst := os.Getenv("MARMOT_ROOT")
	if inst == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		inst = r
	}
	marmot := filepath.Join(inst, "build", "bin", "marmot")
	for _, f := range []string{marmot, filepath.Join(inst, "build", "bin", "marmot-backend")} {
		if _, err := os.Stat(f); err != nil {
			t.Skip("no installed backend")
		}
	}
	dir := t.TempDir()
	root, src := filepath.Join(dir, "root"), filepath.Join(dir, "prog")
	privateRoot(t, inst, root)
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/relink\n\ngo 1.24\n")
	write("main.go", "package main\n\nfunc main() { println(\"one\") }\n")
	build := func(want string) string {
		t.Helper()
		cmd := exec.Command(marmot, "build", "-v", "-buildvcs=false")
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "MARMOT_ROOT="+root, "MARMOT_TIER1=1", "MARMOT_OUTPUT=human", "MARMOT_RELINK=")
		log, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		got, err := exec.Command(filepath.Join(src, "relink")).CombinedOutput()
		if err != nil || string(got) != want {
			t.Fatalf("the program printed %q (%v), want %q\n%s", got, err, want, log)
		}
		return string(log)
	}
	wait := func(what string, done func() bool) {
		t.Helper()
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		end := time.After(2 * time.Minute)
		for !done() {
			select {
			case <-tick.C:
			case <-end:
				log, _ := os.ReadFile(filepath.Join(root, "build", "cache", "tier1", "relink.log"))
				t.Fatalf("no %s after two minutes\n%s", what, log)
			}
		}
	}
	spool := filepath.Join(root, "build", "cache", "tier1")
	idle := func(lock string) func() bool {
		return func() bool {
			f, err := os.OpenFile(filepath.Join(spool, lock), os.O_CREATE|os.O_RDWR, 0o644)
			if err != nil {
				return false
			}
			defer func() { _ = f.Close() }()
			return tryLock(f)
		}
	}
	exe := func() []byte {
		b, err := os.ReadFile(filepath.Join(src, "relink"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	if log := build("one\n"); strings.Contains(log, "up to date") {
		t.Fatalf("the first build was up to date:\n%s", log)
	}
	first := exe()
	wait("round of tier 1", func() bool { _, err := os.Stat(filepath.Join(spool, "epoch")); return err == nil })
	wait("end of tier 1", idle(".lock"))
	log := build("one\n")
	if !strings.Contains(log, "up to date") || !strings.Contains(log, "relink: started") || strings.Contains(log, "loaded ") {
		t.Fatalf("a build without a change waited for the new objects:\n%s", log)
	}
	if !bytes.Equal(exe(), first) {
		t.Error("the build did not copy the executable it had")
	}
	wait("background link", func() bool {
		log, _ := os.ReadFile(filepath.Join(spool, "relink.log"))
		return bytes.Contains(log, []byte("linked ")) && idle("relink.lock")()
	})
	log = build("one\n")
	if !strings.Contains(log, "up to date") || strings.Contains(log, "relink:") {
		t.Errorf("the build after the background link was not up to date:\n%s", log)
	}
	if bytes.Equal(exe(), first) {
		t.Error("the background link left the old executable")
	}

	if err := os.WriteFile(filepath.Join(spool, "epoch"), []byte("another round"), 0o644); err != nil {
		t.Fatal(err)
	}
	if log := build("one\n"); !strings.Contains(log, "relink: started") {
		t.Errorf("no background link after another round:\n%s", log)
	}
	write("main.go", "package main\n\nfunc main() { println(\"two\") }\n")
	build("two\n")
	wait("background link", idle("relink.lock"))
	build("two\n")
	quiet := 0 // the background processes write below the test's directory
	wait("end of the background work", func() bool {
		if !idle(".lock")() || !idle("relink.lock")() {
			quiet = 0
		}
		quiet++
		return quiet > 20
	})
}
