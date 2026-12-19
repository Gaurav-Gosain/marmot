package mgo

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A damaged stored answer reads as a miss: cut, emptied, one byte flipped,
// or a file from an older marmot that has no checked trailer. A flipped
// byte inside a number (N, an edit offset) still parsed as JSON before the
// trailer, and gave a wrong answer.
func TestStoredDamageIsMiss(t *testing.T) {
	path := filepath.Join(t.TempDir(), "k.json")
	stored := []storedResult{{Result: Result{N: 2, LastError: true}, Known: true}}
	writeStored(path, stored)
	got, ok := readStored(path, 1)
	if !ok || len(got) != 1 || got[0].N != 2 || !got[0].Known {
		t.Fatalf("read after write: %+v %v", got, ok)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{
		"cut in half":      raw[:len(raw)/2],
		"emptied":          nil,
		"one byte flipped": func() []byte { c := bytes.Clone(raw); c[bytes.IndexByte(c, '2')] = '3'; return c }(),
		"no trailer":       plain,
	} {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, ok := readStored(path, 1); ok {
			t.Errorf("%s: read %+v, want a miss", name, got)
		}
	}
}
