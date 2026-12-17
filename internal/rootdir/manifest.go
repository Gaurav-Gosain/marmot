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
// manifest, DIR/.manifest: each regular file with its size, modification
// time and CRC-32C, each link with its target. DirOK checks a tree on each
// use by size and time alone, and hashes a file only when those differ, so
// a check costs about one lstat per entry. A tree whose check fails is
// built again under a temporary name and swapped in by ReplaceDir: nothing
// is deleted at the path that other builds read.

const manifestName = ".manifest"

// WriteManifest writes the manifest of dir. The writer calls it last, when
// the tree is complete.
func WriteManifest(dir string) error {
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == manifestName || d.IsDir() {
			return nil
		}
		switch {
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
			fmt.Fprintf(&b, "f\t%d\t%d\t%s\t%s\n", st.Size(), st.ModTime().UnixNano(), strings.TrimSpace(ck), rel)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return WriteEntry(filepath.Join(dir, manifestName), []byte(b.String()))
}

// DirOK reports whether dir matches its manifest. A missing manifest (a
// tree from before manifests) does not match.
func DirOK(dir string) bool {
	data, ok := ReadEntry(filepath.Join(dir, manifestName))
	if !ok {
		return false
	}
	for line := range strings.Lines(string(data)) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		switch {
		case len(f) == 3 && f[0] == "l":
			if target, err := os.Readlink(filepath.Join(dir, f[2])); err != nil || target != f[1] {
				return false
			}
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
	return true
}

// ReplaceDir puts the complete tree tmp at dst. An existing dst is renamed
// aside first and removed after the swap, so dst names one whole tree at
// every moment. When another process put its tree at dst meanwhile and
// that tree is good, tmp is dropped.
func ReplaceDir(tmp, dst string) error {
	if err := os.Rename(tmp, dst); err == nil {
		return nil
	}
	old := fmt.Sprintf("%s.old%d-%d", dst, os.Getpid(), time.Now().UnixNano())
	if err := os.Rename(dst, old); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.RemoveAll(tmp) // best effort: another tree won
		if DirOK(dst) {
			_ = os.RemoveAll(old)
			return nil
		}
		return err
	}
	_ = os.RemoveAll(old) // the damaged tree, renamed away from dst
	return nil
}
