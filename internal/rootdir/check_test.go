package rootdir

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestDirManifest(t *testing.T) {
	base := t.TempDir()
	tree := func(name string) string {
		t.Helper()
		d := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Join(d, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "a.go"), []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "sub", "b.go"), []byte("package b\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/nowhere/c.go", filepath.Join(d, "c.go")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/nowhere/d.go", filepath.Join(d, "sub", "d.go")); err != nil {
			t.Fatal(err)
		}
		if err := WriteManifest(d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	dst := tree("dst")
	if !DirOK(dst) {
		t.Fatal("a fresh tree does not match its manifest")
	}
	// Same content, another time: the hash decides, and it matches.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dst, "a.go"), later, later); err != nil {
		t.Fatal(err)
	}
	if !DirOK(dst) {
		t.Error("a touched file with the same content fails the check")
	}
	sub := filepath.Join(dst, "sub")
	for _, c := range []struct {
		name   string
		damage func()
	}{
		// Each damage comes right after the tree is written, in the same
		// tick of a coarse clock.
		{"file changed, same size", func() { _ = os.WriteFile(filepath.Join(dst, "a.go"), []byte("package x\n"), 0o644) }},
		{"file removed", func() { _ = os.Remove(filepath.Join(sub, "b.go")) }},
		{"file added", func() { _ = os.WriteFile(filepath.Join(sub, "x.go"), nil, 0o644) }},
		{"file added on top", func() { _ = os.WriteFile(filepath.Join(dst, "x.go"), nil, 0o644) }},
		{"link changed", func() {
			_ = os.Remove(filepath.Join(dst, "c.go"))
			_ = os.Symlink("/elsewhere", filepath.Join(dst, "c.go"))
		}},
		{"link in sub changed", func() {
			_ = os.Remove(filepath.Join(sub, "d.go"))
			_ = os.Symlink("/elsewhere", filepath.Join(sub, "d.go"))
		}},
		{"link in sub removed", func() { _ = os.Remove(filepath.Join(sub, "d.go")) }},
		{"manifest damaged", func() { _ = os.WriteFile(filepath.Join(dst, manifestName), []byte("f\t1"), 0o644) }},
	} {
		name, damage := c.name, c.damage

		damage()
		if DirOK(dst) {
			t.Errorf("%s: the tree still matches", name)
		}
		if err := ReplaceDir(tree("tmp"), dst); err != nil {
			t.Fatal(err)
		}
		if !DirOK(dst) {
			t.Fatalf("%s: the replaced tree does not match", name)
		}
	}
	// A good dst stays: another build may read it. The second tree is
	// dropped.
	mark := filepath.Join(dst, "sub", "b.go")
	before, _ := os.Stat(mark)
	if err := ReplaceDir(tree("tmp"), dst); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(mark); err != nil || !os.SameFile(before, after) {
		t.Error("ReplaceDir replaced a good tree")
	}
	if ents, _ := os.ReadDir(base); len(ents) != 2 {
		t.Errorf("ReplaceDir left %d entries in the parent, want dst and its lock", len(ents))
	}
}
