package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestStdAutoDecide(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	base := stdAutoState{tier1: true, interactive: true, native: true, unix: true, headroom: -1, now: now}
	for _, c := range []struct {
		name   string
		edit   func(*stdAutoState)
		action string
	}{
		{"fresh", func(*stdAutoState) {}, "run"},
		{"tier1 off", func(s *stdAutoState) { s.tier1 = false }, ""},
		{"CI", func(s *stdAutoState) { s.ci = true }, ""},
		{"no terminal", func(s *stdAutoState) { s.interactive = false }, ""},
		{"keyed switch", func(s *stdAutoState) { s.keyed = true }, ""},
		{"cross target", func(s *stdAutoState) { s.native = false }, ""},
		{"not unix", func(s *stdAutoState) { s.unix = false }, ""},
		{"installed", func(s *stdAutoState) { s.marker = "ok" }, ""},
		{"failed an hour ago", func(s *stdAutoState) { s.marker, s.waitSince = "wait", now.Add(-time.Hour) }, ""},
		{"failed two days ago", func(s *stdAutoState) { s.marker, s.waitSince = "wait", now.Add(-48*time.Hour) }, "run"},
		{"small headroom", func(s *stdAutoState) { s.headroom = 512 << 20 }, "hint"},
		{"enough headroom", func(s *stdAutoState) { s.headroom = 2 << 30 }, "run"},
	} {
		s := base
		c.edit(&s)
		if got, reason := stdAutoDecide(s); got != c.action {
			t.Errorf("%s: action %q (%s), want %q", c.name, got, reason, c.action)
		}
	}
}

func TestStdAutoMarker(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m")
	if k, _ := readStdAutoMarker(p); k != "" {
		t.Fatalf("missing marker reads %q", k)
	}
	if err := WriteStdAutoMarker(p, true); err != nil {
		t.Fatal(err)
	}
	if k, _ := readStdAutoMarker(p); k != "ok" {
		t.Errorf("ok marker reads %q", k)
	}
	if err := WriteStdAutoMarker(p, false); err != nil {
		t.Fatal(err)
	}
	if k, since := readStdAutoMarker(p); k != "wait" || time.Since(since) > time.Minute {
		t.Errorf("wait marker reads %q %v", k, since)
	}
}

// TestStdAutoMaybe checks the actions through the starter seam: one start
// under the lock, none while another run holds it, and a hint with a
// marker that holds off the next hint.
func TestStdAutoMaybe(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "build", "cache", "stdauto")
	marker := filepath.Join(dir, "std-x")
	starts := 0
	old := stdAutoStart
	defer func() { stdAutoStart = old }()
	stdAutoStart = func(r, log string, lock *os.File) error {
		starts++
		if r != root || lock == nil {
			t.Errorf("start(%q, %q)", r, log)
		}
		// The starter wrote "wait" first: a killed run waits a day.
		if k, _ := readStdAutoMarker(marker); k != "wait" {
			t.Errorf("marker before the start reads %q, want wait", k)
		}
		return nil
	}
	logf := func(string, ...any) {}
	run := stdAutoState{tier1: true, interactive: true, native: true, unix: true, headroom: -1, now: time.Now()}
	var w bytes.Buffer
	stdAutoMaybe(root, dir, marker, run, &w, logf)
	if starts != 1 || !strings.Contains(w.String(), "MARMOT_STD_AUTO=0") {
		t.Fatalf("fresh: %d starts, output %q", starts, w.String())
	}

	// Another run holds the lock: no start.
	held, err := os.OpenFile(filepath.Join(dir, "std.lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !tryLock(held) {
		t.Fatal("cannot take the lock")
	}
	stdAutoMaybe(root, dir, marker, run, &w, logf)
	held.Close()
	if starts != 1 {
		t.Fatalf("held lock: %d starts, want 1", starts)
	}

	// Small headroom: a hint, and the marker holds the next one off.
	w.Reset()
	small := run
	small.headroom = 100 << 20
	stdAutoMaybe(root, dir, marker, small, &w, logf)
	if starts != 1 || !strings.Contains(w.String(), "MARMOT_CACHE_MAX_MB") {
		t.Fatalf("hint: %d starts, output %q", starts, w.String())
	}
	small.marker, small.waitSince = readStdAutoMarker(marker)
	if a, _ := stdAutoDecide(small); a != "" {
		t.Errorf("after a hint the next build does %q, want nothing", a)
	}
}

func TestStdAutoKeyedAndCI(t *testing.T) {
	if keyedSwitchSet([]string{"MARMOT_STD_AUTO=1", "MARMOT_TIER1=1", "MARMOT_SLOTS=0", "MARMOT_MAX_JOBS=2", "PATH=/bin"}) {
		t.Error("switches without a code effect count as keyed")
	}
	if !keyedSwitchSet([]string{"MARMOT_TIER0_ROTATE=0"}) {
		t.Error("MARMOT_TIER0_ROTATE=0 does not count as keyed")
	}
	for v, want := range map[string]bool{"": false, "0": false, "false": false, "true": true, "1": true} {
		if got := ciSet(func(string) string { return v }); got != want {
			t.Errorf("CI=%q: %v, want %v", v, got, want)
		}
	}
}

func TestStdAutoJobs(t *testing.T) {
	for _, c := range []struct {
		cpus int
		mem  int64
		want int
	}{{16, 32 << 10, 8}, {16, 8 << 10, 2}, {16, 0, 8}, {1, 4 << 10, 1}, {3, 0, 1}} {
		if got := stdAutoJobs(c.cpus, c.mem); got != c.want {
			t.Errorf("stdAutoJobs(%d, %d) = %d, want %d", c.cpus, c.mem, got, c.want)
		}
	}
}

// TestStdAutoMarkerPath checks that the marker is in cache/stdauto and names
// the host target.
func TestStdAutoMarkerPath(t *testing.T) {
	root := t.TempDir()
	m := StdAutoMarker(root)
	if filepath.Dir(m) != filepath.Join(root, "build", "cache", "stdauto") {
		t.Errorf("marker %s not in cache/stdauto", m)
	}
	if !strings.HasSuffix(m, "-"+runtime.GOOS+"-"+runtime.GOARCH) || m != StdAutoMarker(root) {
		t.Errorf("marker %s: want a stable name for the host target", m)
	}
}
