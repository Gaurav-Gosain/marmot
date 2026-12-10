// Package playfs holds what the browser playground's tools (deploy/play/bundle,
// deploy/play/pack, deploy/play/stdobj) share: the packages a playground program may import,
// copying a package's Go files and writing a directory as a tar the page loads (memfs.js
// loadTar).
package playfs

import (
	"archive/tar"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/hostmod"
)

// Packages are the standard packages a playground program may import (with their
// dependencies). Others report that they are not in the playground.
var Packages = strings.Fields(`
	bufio bytes cmp container/heap container/list container/ring context crypto/md5
	crypto/sha256 encoding/base64 encoding/binary encoding/csv encoding/hex encoding/json
	errors fmt hash/crc32 hash/fnv io iter maps math math/big math/bits math/cmplx math/rand
	math/rand/v2 os path reflect regexp runtime slices sort strconv strings sync sync/atomic
	text/tabwriter text/template time unicode unicode/utf16 unicode/utf8 unique`)

// HostPackages are the host packages (hostmod.Packages, by their path in root) that a
// playground program may import: those whose imports are all in Packages, unsafe or other
// such host packages. A host package that needs more (net/http) stays out. A program for a
// web page (web) may also import the packages that call the page (internal/hostcall and
// the packages that import it); a program for the console may not.
func HostPackages(root string, web bool) ([]string, error) {
	imports := map[string][]string{}
	missing := map[string]bool{}
	for _, p := range hostmod.Packages {
		dir := filepath.Join(root, filepath.FromSlash(p))
		ents, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			missing[p] = true // a root that holds only some of them (the playground's)
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			n := e.Name()
			if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
				continue
			}
			// Every file, whatever its build tags: CopyGoFiles copies them all.
			f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, n), nil, parser.ImportsOnly)
			if err != nil {
				return nil, err
			}
			for _, im := range f.Imports {
				path, err := strconv.Unquote(im.Path.Value)
				if err != nil {
					return nil, err
				}
				imports[p] = append(imports[p], path)
			}
		}
	}
	ok := map[string]bool{"unsafe": true}
	for _, p := range Packages {
		ok[p] = true
	}
	in := map[string]bool{}
	for _, p := range hostmod.Packages {
		in[p] = !missing[p] && (web || p != "internal/hostcall")
	}
	for changed := true; changed; {
		changed = false
		for _, p := range hostmod.Packages {
			if !in[p] {
				continue
			}
			for _, im := range imports[p] {
				rel, host := strings.CutPrefix(im, hostmod.Module+"/")
				if host && !in[rel] || !host && !ok[im] {
					in[p], changed = false, true
					break
				}
			}
		}
	}
	var out []string
	for _, p := range hostmod.Packages {
		if in[p] {
			out = append(out, p)
		}
	}
	return out, nil
}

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
