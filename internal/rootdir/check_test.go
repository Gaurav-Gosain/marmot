package rootdir

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// damaged lists what a crash, a full disk or a bad disk can do to a file.
var damaged = map[string]func([]byte) []byte{
	"cut in half":      func(b []byte) []byte { return b[:len(b)/2] },
	"emptied":          func([]byte) []byte { return nil },
	"one byte flipped": func(b []byte) []byte { c := bytes.Clone(b); c[len(c)/2] ^= 0xff; return c },
	"zero-filled":      func(b []byte) []byte { return make([]byte, len(b)) },
	"one byte added":   func(b []byte) []byte { return append(bytes.Clone(b), 'x') },
}

func TestEntryTrailer(t *testing.T) {
	p := filepath.Join(t.TempDir(), "e")
	data := bytes.Repeat([]byte("entry data "), 100)
	if err := WriteEntry(p, data); err != nil {
		t.Fatal(err)
	}
	got, ok := ReadEntry(p)
	if !ok || !bytes.Equal(got, data) {
		t.Fatalf("ReadEntry = %q, %v; want the data", got, ok)
	}
	if err := WriteEntry(p, nil); err != nil {
		t.Fatal(err)
	}
	if got, ok := ReadEntry(p); !ok || len(got) != 0 {
		t.Fatalf("an empty entry reads as %q, %v", got, ok)
	}
	if err := WriteEntry(p, data); err != nil {
		t.Fatal(err)
	}
	whole, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	for name, damage := range damaged {
		if err := os.WriteFile(p, damage(whole), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, ok := ReadEntry(p); ok {
			t.Errorf("%s: the damaged entry reads as good", name)
		}
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := ReadEntry(p); ok {
		t.Errorf("an entry without a trailer reads as good")
	}
}

func TestEntryCheckFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exe")
	data := bytes.Repeat([]byte{0x7f, 'E', 'L', 'F', 0}, 1000)
	if err := os.WriteFile(p, data, 0o755); err != nil {
		t.Fatal(err)
	}
	if EntryOK(p) {
		t.Fatal("an entry without a check file is good")
	}
	ck, err := FileCheck(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteCheck(p, ck); err != nil {
		t.Fatal(err)
	}
	if !EntryOK(p) {
		t.Fatal("the entry does not match its own check")
	}
	for name, damage := range damaged {
		if err := os.WriteFile(p, damage(data), 0o755); err != nil {
			t.Fatal(err)
		}
		if EntryOK(p) {
			t.Errorf("%s: the damaged entry is good", name)
		}
	}
	if err := os.WriteFile(p, data, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, damage := range damaged {
		if err := os.WriteFile(p+".ck", damage([]byte(ck)), 0o644); err != nil {
			t.Fatal(err)
		}
		if EntryOK(p) {
			t.Errorf("check file %s: the entry is good", name)
		}
	}
}
