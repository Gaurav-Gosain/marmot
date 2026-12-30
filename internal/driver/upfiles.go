package driver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/cgo"
	"github.com/Gaurav-Gosain/marmot/internal/loader"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
	"golang.org/x/tools/go/packages"
)

// The up-to-date manifest, build/cache/exe-STAMP.files: the source files of
// the build that made exe-STAMP, taken from its own load, so the shortcut
// checks exactly the files the build compiled. Before, the stamp took its
// files from a go list of its own, run with cgo off: a package imported
// only from a file that imports "C" was not in it, and an edit there gave
// the old executable ("up to date"). Bug class: a second listing of the
// inputs that can drift from the build's (build tags, GOOS files, cgo,
// embed, overlays).
//
// What is recorded:
//   - every Go file of every package (ignored ones too: a new build
//     constraint is an edit), every other file go list gives, every
//     embedded file, go.mod, go.sum and go.work;
//   - for a cgo package, every file of its directory and of each -I
//     directory inside its module (headers, C and assembly files);
//   - the names of all entries of each of those directories: a new file
//     can join a package or match an embed pattern without changing a
//     recorded file;
//   - the output of each #cgo pkg-config line.
//
// A file is compared by size and modification time, and also by contents
// when it changed less than upRacy before the build recorded it: an edit
// in the same clock tick as the build's read keeps both. Overlays are in
// the stamp itself, by contents. Generated files (the cgo output in
// build/cache) are not recorded: their inputs are.

const upRacy = 2 * time.Second

type upFile struct {
	Path  string
	Size  int64
	Mtime int64
	Hash  string `json:",omitempty"`
}

type upDir struct {
	Path  string
	Names string
}

type upPkgConfig struct {
	Args []string
	Out  string
}

type upManifest struct {
	V         int
	Exe       string // the check of the executable (rootdir.FileCheck)
	Name      string // the output of a build that is given none
	Epoch     string `json:",omitempty"` // the round of background tier 1 it links (relink.go)
	Files     []upFile
	Dirs      []upDir
	PkgConfig []upPkgConfig `json:",omitempty"`
}

const upVersion = 5

// upInputs is what recordUpInputs saw when the loader listed the files.
type upInputs struct {
	m   upManifest
	err error // the build cannot be recorded
}

// Take the manifest from the loader's file lists. Waiting until after SSA
// could pair an edit made during the load with an old executable.
// writeUpManifest rechecks these inputs before publishing the manifest.
func (b *build) recordUpInputs(all []*packages.Package, cg map[string]*cgo.Package) {
	b.up = &upInputs{}
	cache := filepath.Join(b.cfg.Root, "build", "cache") + string(filepath.Separator)
	files := map[string]bool{}
	dirs := map[string]bool{}
	add := func(f string) {
		if strings.HasPrefix(f, cache) {
			return
		}
		if strings.HasPrefix(filepath.Base(f), "zz_marmot") {
			if _, err := os.Stat(f); err != nil {
				return // a file the loader generates (embed, assembly, runtime helpers): its inputs are recorded
			}
		}
		if _, ok := b.cfg.Overlay[f]; ok {
			return
		}
		files[f] = true
		dirs[filepath.Dir(f)] = true
	}
	addDir := func(d string) {
		ents, err := os.ReadDir(d)
		if err != nil {
			b.up.err = err
			return
		}
		dirs[d] = true
		for _, e := range ents {
			if e.Type().IsRegular() {
				add(filepath.Join(d, e.Name()))
			}
		}
	}
	for _, p := range all {
		if len(p.GoFiles) == 0 && len(p.CompiledGoFiles) == 0 && p.PkgPath != "unsafe" {
			b.up.err = fmt.Errorf("package %s has no file list", p.PkgPath)
			return
		}
		for d := range loader.EmbedDirs(p) {
			dirs[d] = true
		}
		for _, list := range [][]string{p.GoFiles, p.CompiledGoFiles, p.OtherFiles, p.IgnoredFiles, p.EmbedFiles} {
			for _, f := range list {
				add(f)
			}
		}
	}
	paths := make([]string, 0, len(cg))
	for path := range cg {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		c := cg[path]
		addDir(c.Dir)
		for _, d := range moduleIncludeDirs(c) {
			addDir(d)
		}
		if len(c.PkgConfig) > 0 {
			out, err := pkgConfigOut(c.PkgConfig)
			if err != nil {
				b.up.err = err
				return
			}
			b.up.m.PkgConfig = append(b.up.m.PkgConfig, upPkgConfig{Args: c.PkgConfig, Out: out})
		}
	}
	for _, f := range b.upMods {
		add(f)
	}
	now := time.Now()
	for f := range files {
		e, err := upFileOf(f, now)
		if err != nil {
			b.up.err = err
			return
		}
		b.up.m.Files = append(b.up.m.Files, e)
	}
	for d := range dirs {
		b.up.m.Dirs = append(b.up.m.Dirs, upDir{Path: d, Names: loader.EntryNames(d)})
	}
	sort.Slice(b.up.m.Files, func(i, j int) bool { return b.up.m.Files[i].Path < b.up.m.Files[j].Path })
	sort.Slice(b.up.m.Dirs, func(i, j int) bool { return b.up.m.Dirs[i].Path < b.up.m.Dirs[j].Path })
}

// upFileOf is the entry of f; its contents are hashed when it changed less
// than upRacy before now.
func upFileOf(f string, now time.Time) (upFile, error) {
	fi, err := os.Stat(f)
	if err != nil {
		return upFile{}, err
	}
	e := upFile{Path: f, Size: fi.Size(), Mtime: fi.ModTime().UnixNano()}
	if now.Sub(fi.ModTime()) < upRacy {
		if e.Hash, err = upHash(f); err != nil {
			return upFile{}, err
		}
	}
	return e, nil
}

func upHash(f string) (string, error) {
	r, err := os.Open(f)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }() // read only
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)[:16]), nil
}

// moduleIncludeDirs returns the -I and -isystem directories of a cgo
// package that are inside its module (vendored C headers). Directories
// outside it belong to the system or the toolchain, as with go build.
func moduleIncludeDirs(c *cgo.Package) []string {
	mod := c.Dir
	for {
		if _, err := os.Stat(filepath.Join(mod, "go.mod")); err == nil {
			break
		}
		up := filepath.Dir(mod)
		if up == mod {
			mod = c.Dir
			break
		}
		mod = up
	}
	var out []string
	for i := 0; i < len(c.CFLAGS); i++ {
		d := ""
		switch f := c.CFLAGS[i]; {
		case (f == "-I" || f == "-isystem") && i+1 < len(c.CFLAGS):
			i++
			d = c.CFLAGS[i]
		case strings.HasPrefix(f, "-I"):
			d = f[2:]
		case strings.HasPrefix(f, "-isystem"):
			d = f[len("-isystem"):]
		}
		if d == "" {
			continue
		}
		if !filepath.IsAbs(d) {
			d = filepath.Join(c.Dir, d)
		}
		d = filepath.Clean(d)
		if d != c.Dir && (d == mod || strings.HasPrefix(d, mod+string(filepath.Separator))) {
			out = append(out, d)
		}
	}
	return out
}

func pkgConfigOut(args []string) (string, error) {
	cf, lf, err := cgo.PkgConfig(args)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%q %q", cf, lf), nil
}

// writeUpManifest saves the manifest of this build for the executable
// whose check is exe. A file that changed since recordUpInputs (an edit
// during the build) saves none: the next build compiles again.
func (b *build) writeUpManifest(path, exe, name, out string) error {
	if b.up == nil {
		return errors.New("no file list of the build")
	}
	if b.up.err != nil {
		return fmt.Errorf("no file list of the build: %v", b.up.err)
	}
	if why := b.up.m.changed(out); why != "" {
		return fmt.Errorf("not saved: %s during the build", why)
	}
	m := b.up.m
	m.V, m.Exe, m.Name, m.Epoch = upVersion, exe, name, b.epoch
	data, err := json.Marshal(&m)
	if err != nil {
		return err
	}
	return rootdir.WriteEntry(path, data)
}

func readUpManifest(path string) (*upManifest, bool) {
	data, ok := rootdir.ReadEntry(path)
	if !ok {
		return nil, false
	}
	var m upManifest
	if json.Unmarshal(data, &m) != nil || m.V != upVersion || m.Exe == "" || m.Name == "" {
		return nil, false
	}
	return &m, true
}

// changed says what differs from the manifest, or "" when nothing does. The
// name of out, the output of the build that asks, does not count: go build
// too writes the program beside its sources.
func (m *upManifest) changed(out string) string {
	if p, err := filepath.Abs(out); err == nil {
		out = p
	}
	for _, d := range m.Dirs {
		if namesWithout(d.Path, loader.EntryNames(d.Path), out) != namesWithout(d.Path, d.Names, out) {
			return d.Path + " has a new, removed or changed entry"
		}
	}
	if why := m.filesChanged(nil); why != "" {
		return why
	}
	for _, pc := range m.PkgConfig {
		if out, err := pkgConfigOut(pc.Args); err != nil || out != pc.Out {
			return fmt.Sprintf("pkg-config %s gives other flags", strings.Join(pc.Args, " "))
		}
	}
	return ""
}

// namesWithout is names, the loader.EntryNames of dir, without the regular
// file out.
func namesWithout(dir, names, out string) string {
	if filepath.Dir(out) != dir {
		return names
	}
	entry := "0:" + filepath.Base(out) + "/"
	if rest, ok := strings.CutPrefix(names, entry); ok {
		return rest
	}
	return strings.Replace(names, "/"+entry, "/", 1)
}

// The full loader reads syntax before it can list the files. Compare
// the parser's bytes once, without making every later executable hit
// reread all of the standard library.
type parsedFiles struct{ first sync.Map }

func (p *parsedFiles) record(name string, src []byte) {
	sum := sha256.Sum256(src)
	p.first.LoadOrStore(name, hex.EncodeToString(sum[:16]))
}

func (m *upManifest) filesChanged(parsed *parsedFiles) string {
	for _, f := range m.Files {
		fi, err := os.Stat(f.Path)
		if err != nil {
			return f.Path + " is missing"
		}
		if fi.Size() != f.Size || fi.ModTime().UnixNano() != f.Mtime {
			return f.Path + " changed"
		}
		if parsed != nil {
			if hash, ok := parsed.first.Load(f.Path); ok {
				f.Hash = hash.(string)
			}
		}
		if f.Hash != "" {
			if h, err := upHash(f.Path); err != nil || h != f.Hash {
				return f.Path + " changed"
			}
		}
	}
	return ""
}
