package driver

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Fuzz targets for the cache decoders of the driver: none may panic, and
// none may read a header no writer writes as a hit. go test runs the seeds
// (testdata/fuzz); the queue job runs each target with -fuzz.

// FuzzModuleHeader: the header lines of a cached module (escHeader, then
// partsHeader). A hit has between 1 and maxModuleParts parts.
func FuzzModuleHeader(f *testing.F) {
	f.Add([]byte(escHeader + "abc\n" + partsHeader + "3\nmodule {}\n"))
	f.Add([]byte(partsHeader + "2 instances-../bad\n"))
	f.Add([]byte(partsHeader + "3 instances-1234\n"))
	f.Add([]byte(partsHeader + "0\n"))
	f.Add([]byte(partsHeader + "-1\n"))
	f.Add([]byte("module {}\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, n, _, ok := parseModuleHeader(bufio.NewReader(bytes.NewReader(b)))
		if ok && (n < 1 || n > maxModuleParts) {
			t.Errorf("header %q: %d parts and a hit", b, n)
		}
	})
}

// FuzzVCSCache: the modified-state cache of a worktree. An entry whose
// header names another revision is never a hit.
func FuzzVCSCache(f *testing.F) {
	f.Add([]byte(vcsCacheHeader + "  r1 0\ne\tx\tmissing\n"))
	f.Add([]byte(vcsCacheHeader + "\tr1\t1\ne\tx\tmissing\n"))
	f.Add([]byte(vcsCacheHeader + "  r2 0\ne\tx\tmissing\n"))
	f.Add([]byte(vcsCacheHeader + " r1 0\ne\tgo.mod\t1 2\n"))
	f.Add([]byte(vcsCacheHeader + " r1 1\ng\t/abs\tx\n"))
	f.Add([]byte(vcsCacheHeader + " r2 0\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		dir := t.TempDir()
		p := filepath.Join(dir, "vcs")
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		_, ok := vcsCacheGet(p, dir, "r1")
		if !ok {
			return
		}
		// The reader permits whitespace between fields. Only the first line
		// names the revision, so entries below it cannot satisfy this check.
		head, _, _ := bytes.Cut(b, []byte("\n"))
		fields := bytes.Fields(head)
		if len(fields) != 4 || string(fields[0])+" "+string(fields[1]) != vcsCacheHeader || string(fields[2]) != "r1" {
			t.Errorf("entry %q is a hit for r1", b)
		}
	})
}
