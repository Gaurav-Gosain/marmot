package rootdir

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A pin keeps the bytes a build looked up: removing the entry or renaming
// a new file over it does not reach the pin. End removes the pin dir, and
// a trim removes the pin dirs of processes that are gone.
func TestPin(t *testing.T) {
	root := t.TempDir()
	p := oldEntry(t, root, "mlir/k.mlir", 10)
	if err := os.WriteFile(p, []byte("old text"), 0o644); err != nil {
		t.Fatal(err)
	}
	ps := NewPins(root)
	pin, ok := ps.Pin(p)
	if !ok {
		t.Fatal("no pin of an entry that exists")
	}
	tmp := p + ".new"
	os.WriteFile(tmp, []byte("new text"), 0o644)
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(pin); err != nil || string(b) != "old text" {
		t.Errorf("pin after a rename over the entry: %q %v", b, err)
	}
	os.Remove(p)
	if b, err := os.ReadFile(pin); err != nil || string(b) != "old text" {
		t.Errorf("pin after the entry was removed: %q %v", b, err)
	}
	if _, ok := ps.Pin(p); ok {
		t.Error("a pin of an entry that is gone")
	}
	if ps.Links != 1 || ps.Misses != 1 {
		t.Errorf("counts: %s", ps.Summary())
	}
	// Pins are not cache entries: a trim does not count or remove them.
	if _, n := CacheSize(root); n != 0 {
		t.Errorf("cache entries with only a pin: %d", n)
	}
	dir := filepath.Dir(pin)
	ps.End()
	if _, err := os.Stat(dir); err == nil {
		t.Error("End left the pin dir")
	}
	// The pin dir of a process that is gone.
	dead := filepath.Join(CacheDir(root), pinsDir, "999999999-1")
	os.MkdirAll(dead, 0o755)
	t.Setenv("MARMOT_CACHE_MAX_MB", "1")
	if _, _, err := TrimCache(root, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dead); err == nil {
		t.Error("the trim left the pin dir of a process that is gone")
	}
}

// An open descriptor under procfs can be copied, but cannot be linked
// into the cache. Both Pin and Keep must preserve earlier copies.
func TestPinCopy(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires procfs")
	}
	dir := t.TempDir()
	f, err := os.CreateTemp(dir, "source")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p := fmt.Sprintf("/proc/self/fd/%d", f.Fd())
	if _, err := os.Stat(p); err != nil {
		t.Skip("no procfs")
	}
	ps := NewPins(dir)
	defer ps.End()
	var paths [3]string
	for i := range paths {
		if _, err := f.WriteAt([]byte{byte('a' + i)}, 0); err != nil {
			t.Fatal(err)
		}
		var ok bool
		if i == 1 {
			paths[i], ok = ps.Keep(p)
		} else {
			paths[i], ok = ps.Pin(p)
		}
		if !ok {
			t.Fatalf("pin %d failed", i)
		}
	}
	if ps.Copies != 2 || ps.New != 1 {
		t.Fatal(ps.Summary())
	}
	for i, p := range paths {
		if data, err := os.ReadFile(p); err != nil || string(data) != string(rune('a'+i)) {
			t.Fatalf("copy %d: %q %v", i, data, err)
		}
	}
}
