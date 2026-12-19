package rootdir

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The decoders of the cache files must never panic, whatever bytes they
// read, and must read a damaged entry as a miss. Bytes with a correct
// trailer around them are the hard case: the check passes and the decoder
// alone stands between them and a wrong hit. go test runs the seeds; the
// queue job runs each target with -fuzz for a minute.

// FuzzReadEntry: an entry ReadEntry accepts is one WriteEntry writes for
// the same data, byte for byte.
func FuzzReadEntry(f *testing.F) {
	dir := f.TempDir()
	seed := filepath.Join(dir, "seed")
	if err := WriteEntry(seed, []byte("key sum\n")); err != nil {
		f.Fatal(err)
	}
	b, err := os.ReadFile(seed)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(b)
	f.Add([]byte("MCK1"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, raw []byte) {
		p := filepath.Join(t.TempDir(), "e")
		if err := os.WriteFile(p, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		data, ok := ReadEntry(p)
		if !ok {
			return
		}
		q := filepath.Join(t.TempDir(), "w")
		if err := WriteEntry(q, data); err != nil {
			t.Fatal(err)
		}
		if w, _ := os.ReadFile(q); !bytes.Equal(w, raw) {
			t.Errorf("ReadEntry accepted %q, which WriteEntry does not write for its data", raw)
		}
	})
}

// FuzzDirOK: any manifest, with a correct trailer, in an empty tree. DirOK
// must not panic, and must not pass a manifest that names a path outside
// the tree.
func FuzzDirOK(f *testing.F) {
	f.Add([]byte("n\t0\n"))
	f.Add([]byte("d\t1\t0\tsub\n"))
	f.Add([]byte("f\t3\t1\tck1 3 00000000\t../outside\n"))
	f.Add([]byte("l\ttarget\tlink\n"))
	f.Fuzz(func(t *testing.T, manifest []byte) {
		dir := t.TempDir()
		if err := WriteEntry(filepath.Join(dir, manifestName), manifest); err != nil {
			t.Fatal(err)
		}
		ok := DirOK(dir)
		if ok && bytes.Contains(manifest, []byte("..")) {
			for _, line := range bytes.Split(manifest, []byte("\n")) {
				fs := bytes.Split(line, []byte("\t"))
				if p := string(fs[len(fs)-1]); len(fs) > 1 && string(fs[0]) != "n" && !filepath.IsLocal(p) && p != "." {
					t.Errorf("DirOK passed a manifest that names %q", p)
				}
			}
		}
	})
}
