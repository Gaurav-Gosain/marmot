package loader

import (
	"fmt"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// modCacheFiles is the part of a load's overlay beneath GOMODCACHE. The go
// command refuses such entries ("Files beneath GOMODCACHE must not be
// replaced"), but marmot test -coverpkg instruments the packages of
// module-cache dependencies: it replaces their files and adds two of its
// own. The go command lists those packages without the overlay, and the
// incremental loader parses the overlay text. It lists the imports of the
// files on their own (without tests), joins that graph to the build's, adds
// the new files to their packages and links the imports go list did not
// see (addModCacheFiles).
type modCacheFiles struct {
	files   []string // sorted
	imports []string // the import paths of the files, sorted
}

// splitOverlay splits over into the entries for the go command and those
// beneath modCache. over is not changed.
func splitOverlay(over map[string][]byte, modCache string) (goOver map[string][]byte, mc modCacheFiles, err error) {
	goOver = over
	imports := map[string]bool{}
	for name, src := range over {
		if !underDir(name, modCache) {
			continue
		}
		if len(mc.files) == 0 {
			goOver = maps.Clone(over)
		}
		delete(goOver, name)
		mc.files = append(mc.files, name)
		f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
		if err != nil {
			return nil, modCacheFiles{}, err
		}
		for _, is := range f.Imports {
			if p, err := strconv.Unquote(is.Path.Value); err == nil && p != "C" {
				imports[p] = true
			}
		}
	}
	slices.Sort(mc.files)
	mc.imports = slices.Sorted(maps.Keys(imports))
	return goOver, mc, nil
}

// underDir reports whether name is dir or beneath it, as the go command
// compares overlay paths with GOMODCACHE (cleaned, no symlinks resolved).
func underDir(name, dir string) bool {
	if dir == "" {
		return false
	}
	name, dir = filepath.Clean(name), filepath.Clean(dir)
	return name == dir || strings.HasPrefix(name, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}

// addModCacheFiles adds the files of mc that do not exist on disk to the
// packages of the graph in their directory and with their package name,
// and links every import of mc's files that go list did not see (it listed
// the packages without the overlay). imported is the graph of mc.imports,
// listed on its own: its packages join the build's by ID. overlay holds the
// files' text.
func addModCacheFiles(roots, imported []*packages.Package, mc modCacheFiles, overlay map[string][]byte) error {
	if len(mc.files) == 0 {
		return nil
	}
	type info struct {
		name    string
		imports []string
		added   bool
	}
	infos := make(map[string]*info, len(mc.files))
	for _, name := range mc.files {
		f, err := parser.ParseFile(token.NewFileSet(), name, overlay[name], parser.ImportsOnly)
		if err != nil {
			return err
		}
		in := &info{name: f.Name.Name}
		for _, is := range f.Imports {
			if p, err := strconv.Unquote(is.Path.Value); err == nil && p != "C" {
				in.imports = append(in.imports, p)
			}
		}
		if _, err := os.Stat(name); err != nil {
			in.added = true
		}
		infos[name] = in
	}
	byID := map[string]*packages.Package{}
	var all []*packages.Package
	packages.Visit(roots, nil, func(p *packages.Package) {
		all = append(all, p)
		byID[p.ID] = p
	})
	// The imported graph: a package the build has is the build's; the
	// others keep their imports, made the build's packages where it has
	// them (post order: a package's imports are done first).
	packages.Visit(imported, nil, func(p *packages.Package) {
		if byID[p.ID] != nil {
			return
		}
		for path, d := range p.Imports {
			if c := byID[d.ID]; c != nil {
				p.Imports[path] = c
			}
		}
		byID[p.ID] = p
	})
	byPath := map[string]*packages.Package{}
	for _, p := range byID {
		// The package itself, not a test variant ("p [q.test]").
		if p.ID == p.PkgPath {
			byPath[p.PkgPath] = p
		}
	}
	used := map[string]bool{}
	for _, p := range all {
		dir := pkgDir(p) // not p.Dir: the go list cache does not keep it
		for _, name := range mc.files {
			in := infos[name]
			if dir == "" || filepath.Dir(name) != dir || in.name != p.Name {
				continue
			}
			if in.added {
				p.GoFiles = insertFile(p.GoFiles, dir, name)
				p.CompiledGoFiles = insertFile(p.CompiledGoFiles, dir, name)
			} else if !slices.Contains(p.CompiledGoFiles, name) {
				continue // excluded by build constraints
			}
			used[name] = true
			for _, path := range in.imports {
				if p.Imports[path] != nil {
					continue
				}
				d := byPath[path]
				if d == nil {
					return fmt.Errorf("%s imports %s, which the build does not load", name, path)
				}
				if p.Imports == nil {
					p.Imports = map[string]*packages.Package{}
				}
				p.Imports[path] = d
			}
		}
	}
	for _, name := range mc.files {
		if infos[name].added && !used[name] {
			return fmt.Errorf("the overlay adds %s, but no package of the build is in its directory", name)
		}
	}
	return nil
}

// insertFile inserts name into files, a go list file list, after the
// files of dir that sort before it (go list sorts a package's files by
// name, and the order of the files sets the order of initialization).
func insertFile(files []string, dir, name string) []string {
	at := len(files)
	for i, f := range files {
		if filepath.Dir(f) != filepath.Clean(dir) {
			continue
		}
		if filepath.Base(f) > filepath.Base(name) {
			at = i
			break
		}
		at = i + 1
	}
	return slices.Insert(slices.Clip(files), at, name)
}
