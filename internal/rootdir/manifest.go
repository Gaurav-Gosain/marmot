package rootdir

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Directory caches (a merged GOROOT tree, cgo's generated files) carry a
// manifest, DIR/.manifest: each subdirectory with its modification time
// and entry count, each regular file with its size, modification time and
// CRC-32C, each link with its target. DirOK checks a tree on each use by
// times and sizes: it reads a directory's links only when the directory
// changed, and hashes a file only when its time changed. A tree whose
// check fails is built again under a temporary name and swapped in by
// ReplaceDir: nothing is deleted at the path that other builds read.
//
// Times are safe to trust because the manifest is newer than every time
// it records (WriteManifest waits for the clock to pass them): a change
// made later gives a later time, even on a file system with coarse times.

const manifestName = ".manifest"

// WriteManifest writes the manifest of dir. The writer calls it last, when
// the tree is complete.
func WriteManifest(dir string) error {
	var b strings.Builder
	var newest int64
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == manifestName {
			return nil
		}
		switch {
		case d.IsDir():
			if rel == "." {
				return nil // the manifest's own write changes the top directory
			}
			st, err := os.Lstat(p)
			if err != nil {
				return err
			}
			ents, err := os.ReadDir(p)
			if err != nil {
				return err
			}
			newest = max(newest, st.ModTime().UnixNano())
			fmt.Fprintf(&b, "d\t%d\t%d\t%s\n", st.ModTime().UnixNano(), len(ents), rel)
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, "l\t%s\t%s\n", target, rel)
		case d.Type().IsRegular():
			st, err := os.Lstat(p)
			if err != nil {
				return err
			}
			ck, err := FileCheck(p)
			if err != nil {
				return err
			}
			newest = max(newest, st.ModTime().UnixNano())
			fmt.Fprintf(&b, "f\t%d\t%d\t%s\t%s\n", st.Size(), st.ModTime().UnixNano(), strings.TrimSpace(ck), rel)
		}
		return nil
	})
	if err != nil {
		return err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	// The top directory's entry count, without the manifest itself.
	n := 0
	for _, e := range ents {
		if e.Name() != manifestName {
			n++
		}
	}
	fmt.Fprintf(&b, "n\t%d\n", n)
	p := filepath.Join(dir, manifestName)
	for range 1000 {
		if err := WriteEntry(p, []byte(b.String())); err != nil {
			return err
		}
		if st, err := os.Stat(p); err != nil || st.ModTime().UnixNano() > newest {
			return err
		}
		time.Sleep(time.Millisecond)
	}
	return fmt.Errorf("%s: the clock does not pass the times in the tree", dir)
}

// DirOK reports whether dir matches its manifest. A missing manifest (a
// tree from before manifests) does not match.
func DirOK(dir string) bool {
	data, ok := ReadEntry(filepath.Join(dir, manifestName))
	if !ok {
		return false
	}
	changed := map[string]bool{".": true} // the top directory: links always read
	var links [][]string
	for line := range strings.Lines(string(data)) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		switch {
		case len(f) == 2 && f[0] == "n":
			ents, err := os.ReadDir(dir)
			if err != nil || strconv.Itoa(len(ents)-1) != f[1] {
				return false
			}
		case len(f) == 4 && f[0] == "d":
			p := filepath.Join(dir, f[3])
			st, err := os.Lstat(p)
			if err != nil || !st.IsDir() {
				return false
			}
			if strconv.FormatInt(st.ModTime().UnixNano(), 10) == f[1] {
				continue
			}
			// An entry added, removed or renamed: count them, and read
			// the links.
			ents, err := os.ReadDir(p)
			if err != nil || strconv.Itoa(len(ents)) != f[2] {
				return false
			}
			changed[f[3]] = true
		case len(f) == 3 && f[0] == "l":
			links = append(links, f)
		case len(f) == 5 && f[0] == "f":
			p := filepath.Join(dir, f[4])
			st, err := os.Lstat(p)
			if err != nil || !st.Mode().IsRegular() || strconv.FormatInt(st.Size(), 10) != f[1] {
				return false
			}
			if strconv.FormatInt(st.ModTime().UnixNano(), 10) == f[2] {
				continue
			}
			// Same size, another time: the content decides.
			if ck, err := FileCheck(p); err != nil || strings.TrimSpace(ck) != f[3] {
				return false
			}
		default:
			return false
		}
	}
	for _, f := range links {
		if !changed[filepath.Dir(f[2])] {
			continue
		}
		if target, err := os.Readlink(filepath.Join(dir, f[2])); err != nil || target != f[1] {
			return false
		}
	}
	return true
}

// ReplaceDir puts the complete tree tmp at dst, unless dst is already a
// good tree: then tmp is dropped. Two builds that both found dst missing
// or damaged both build a tree; the lock (dst.lock) and the check under it
// keep the first good one, which the other build may already read. A
// damaged dst is renamed aside first and removed after the swap, so dst
// names one whole tree at every moment except the instant between the
// two renames.
func ReplaceDir(tmp, dst string) error {
	lock, err := os.OpenFile(dst+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }() // closing releases the lock
	lockFile(lock, false)
	if DirOK(dst) {
		return os.RemoveAll(tmp)
	}
	old := fmt.Sprintf("%s.old%d-%d", dst, os.Getpid(), time.Now().UnixNano())
	if err := os.Rename(dst, old); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	_ = os.RemoveAll(old) // the damaged tree, renamed away from dst
	return nil
}
