// Package playfs holds what the browser playground's file system tools (deploy/play/bundle,
// deploy/play/pack) share: copying a package's Go files and writing a directory as a tar the
// page loads (memfs.js loadTar).
package playfs

import (
	"archive/tar"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// FixedTime is the modification time of every source file in the playground's file system:
// the export data cache is keyed by file sizes and times, and the browser's in-memory file
// system gives back the tar's.
var FixedTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// CopyGoFiles copies the .go files of directory from (not its tests, not its
// subdirectories) to to, with FixedTime, and returns the bytes copied. go/build reads every
// .go file of a directory, so all of them go, whatever their build tags.
func CopyGoFiles(from, to string) (int64, error) {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return 0, err
	}
	ents, err := os.ReadDir(from)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(from, name)) // follows links
		if err != nil {
			return n, err
		}
		p := filepath.Join(to, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return n, err
		}
		if err := os.Chtimes(p, FixedTime, FixedTime); err != nil {
			return n, err
		}
		n += int64(len(data))
	}
	return n, os.Chtimes(to, FixedTime, FixedTime)
}

// WriteTar writes the tree under dir to out as a tar: entries sorted, paths relative to dir,
// times as they are, GNU long names where USTAR cannot hold them (the page reads GNU 'L'
// entries). keep, when not nil, picks the files (by relative path) that go in, and then a
// directory goes in when a file under it does; with keep nil every directory goes in.
func WriteTar(dir, out string, keep func(rel string, info fs.FileInfo) bool) error {
	var paths []string
	files := map[string]bool{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir {
			return nil
		}
		rel := filepath.ToSlash(strings.TrimPrefix(p, dir+string(filepath.Separator)))
		if !d.IsDir() && keep != nil {
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !keep(rel, info) {
				return nil
			}
		}
		paths = append(paths, p)
		if !d.IsDir() {
			for r := rel; r != "."; r = filepath.ToSlash(filepath.Dir(r)) {
				files[r] = true
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(paths)
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(f)
	for _, p := range paths {
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(strings.TrimPrefix(p, dir+string(filepath.Separator)))
		if st.IsDir() && keep != nil && !files[rel] {
			continue // no file under it goes in
		}
		h := &tar.Header{Name: rel, ModTime: st.ModTime(), Mode: 0o644, Format: tar.FormatUSTAR}
		if st.IsDir() {
			h.Typeflag, h.Name, h.Mode = tar.TypeDir, rel+"/", 0o755
		} else {
			h.Typeflag, h.Size = tar.TypeReg, st.Size()
		}
		if len(h.Name) > 100 {
			h.Format = tar.FormatGNU
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if !st.IsDir() {
			r, err := os.Open(p)
			if err != nil {
				return err
			}
			_, err = io.Copy(tw, r)
			_ = r.Close() // read only
			if err != nil {
				return err
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return f.Close()
}

// ReadTar unpacks a tar that WriteTar wrote into dir, times kept, and returns its files'
// relative paths with their sizes.
func ReadTar(in, dir string) (map[string]int64, error) {
	f, err := os.Open(in)
	if err != nil {
		return nil, err
	}
	defer f.Close() // read only
	out := map[string]int64{}
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		p := filepath.Join(dir, filepath.FromSlash(strings.TrimSuffix(h.Name, "/")))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				return nil, err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return nil, err
			}
			w, err := os.Create(p)
			if err != nil {
				return nil, err
			}
			if _, err := io.Copy(w, tr); err != nil {
				return nil, err
			}
			if err := w.Close(); err != nil {
				return nil, err
			}
			out[filepath.ToSlash(strings.TrimSuffix(h.Name, "/"))] = h.Size
		}
		if err := os.Chtimes(p, h.ModTime, h.ModTime); err != nil {
			return nil, err
		}
	}
}
