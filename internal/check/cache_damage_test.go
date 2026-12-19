package check

import (
	"bytes"
	"os"
	"testing"
)

// A damaged store entry reads as a miss: cut, emptied, one byte flipped, or
// an entry from an older marmot that has no checked trailer. Before the
// trailer, get returned any bytes it found, and engine.go counted any
// non-empty data as a hit.
func TestStoreDamageIsMiss(t *testing.T) {
	s := openStore(t.TempDir())
	key := "ab0123456789"
	data := []byte(`{"diags":["x"]}`)
	s.put(key, data)
	if got := s.get(key); !bytes.Equal(got, data) {
		t.Fatalf("get after put: %q, want %q", got, data)
	}
	raw, err := os.ReadFile(s.path(key))
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{
		"cut in half":      raw[:len(raw)/2],
		"emptied":          nil,
		"one byte flipped": func() []byte { c := bytes.Clone(raw); c[2] ^= 0x40; return c }(),
		"no trailer":       data,
	} {
		if err := os.WriteFile(s.path(key), b, 0o644); err != nil {
			t.Fatal(err)
		}
		if got := s.get(key); got != nil {
			t.Errorf("%s: get = %q, want a miss", name, got)
		}
	}
}
