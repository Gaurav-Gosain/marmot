package rootdir

import (
	"os"
	"path/filepath"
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
