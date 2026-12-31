package driver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"github.com/Gaurav-Gosain/marmot/internal/loader"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

// escapeTags gives code generation the escape tags of every package
// (codegen/esctags.go) in an incremental build with the tags on. A
// package's tags depend on its imports' tags, so they are done in
// dependency order: computed for the packages loaded from source, read from
// the cache for the others (none when absent: their callees then escape).
// The cache key is the package's export key and its imports' hashes. The
// hashes go into the module keys of importers (packageKeys).
//
// A hash covers the tags of the package and of everything it depends on. An
// importer compiles bodies of packages it does not import: an instance of
// g.F calls what g calls. g has no tag for a generic function, so with the
// direct imports' tags alone the importer kept code that puts a value on
// the stack after the function it reaches through g began to keep the
// pointer.
func (b *build) escapeTags(lp *loader.Program, cg *codegen.Program, pkgs []*ssa.Package) {
	if !b.incr || !codegen.EscTagsOn() {
		return
	}
	byPath := map[string]*packages.Package{}
	for _, p := range lp.All {
		byPath[p.PkgPath] = p
	}
	index := make(map[string]int, len(pkgs))
	for i, sp := range pkgs {
		index[sp.Pkg.Path()] = i
	}
	tags := make([]codegen.EscTags, len(pkgs))
	sums := make([]string, len(pkgs)) // per package: its tags and those of all it depends on
	done := make([]chan struct{}, len(pkgs))
	for i := range done {
		done[i] = make(chan struct{})
	}
	// A goroutine per package waits for its imports, then for a slot.
	slots := make(chan struct{}, max(1, maxJobs()))
	var wg sync.WaitGroup
	for i := range pkgs {
		wg.Go(func() {
			defer close(done[i])
			var imports []string
			for _, path := range importPaths(pkgs[i], byPath) {
				if j, ok := index[path]; ok && j != i {
					<-done[j]
					imports = append(imports, path)
				}
			}
			slots <- struct{}{}
			defer func() { <-slots }()
			deps := depTagsSig(imports, index, sums)
			tags[i] = b.packageTags(lp, cg, pkgs[i], byPath, deps)
			sums[i] = tags[i].Hash() + "-" + deps
			cg.AddImportTags(pkgs[i], tags[i])
		})
	}
	wg.Wait()
	byPkg := make(map[*ssa.Package]codegen.EscTags, len(pkgs))
	b.escHash = make(map[string]string, len(pkgs))
	for i, sp := range pkgs {
		byPkg[sp] = tags[i]
		b.escHash[sp.Pkg.Path()] = sums[i]
	}
	cg.SetImportTags(byPkg)
}

// importPaths returns the package paths sp imports, from go list (as
// importTagsKey does). The types package's Imports is no good here: a
// package loaded from export data lists only the packages its exported
// API names (sync/atomic loses unsafe), so the tag key of a warm build
// differed from the cold build's that wrote the entry, every package
// missed its cached tags, and the build loaded them all from source again.
func importPaths(sp *ssa.Package, byPath map[string]*packages.Package) []string {
	var out []string
	if p := byPath[sp.Pkg.Path()]; p != nil {
		for _, imp := range p.Imports {
			out = append(out, imp.PkgPath)
		}
		return out
	}
	for _, imp := range sp.Pkg.Imports() {
		out = append(out, imp.Path())
	}
	return out
}

// depTagsSig is the part of a package's tag cache key that comes from its
// imports: their hashes (sums[index[path]], done), which cover the packages
// below them too.
func depTagsSig(imports []string, index map[string]int, sums []string) string {
	slices.Sort(imports)
	h := sha256.New()
	for _, path := range imports {
		fmt.Fprintf(h, "%s=%s\n", path, sums[index[path]])
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

// packageTags returns the tags of sp: computed when it is loaded from
// source (and cached), else read from the cache. deps is depTagsSig.
func (b *build) packageTags(lp *loader.Program, cg *codegen.Program, sp *ssa.Package, byPath map[string]*packages.Package, deps string) codegen.EscTags {
	path := sp.Pkg.Path()
	ip := lp.Incremental[path]
	if ip == nil || ip.Key == "" || byPath[path] == nil {
		if os.Getenv("MARMOT_DEBUG_TAGS") != "" {
			debugTags("none %s ip=%v key=%v all=%v", path, ip != nil, ip != nil && ip.Key != "", byPath[path] != nil)
		}
		return nil
	}
	// ip.Key covers the package's own files and its imports' API. ModBase
	// adds the generic bodies of its dependencies: the instances the package
	// compiles from them decide its tags too.
	key := ip.Key + "-" + ip.ModBase + "-" + deps
	file := b.escTagsPath(key)
	if !ip.FromSource || ip.GenericOnly {
		// A missing or damaged entry (rootdir.ReadEntry checks it) is a
		// miss: no tags would make the package's callers escape what they
		// pass it, another executable than a clean build gives.
		data, ok := rootdir.ReadEntry(file)
		var t codegen.EscTags
		if !ok || json.Unmarshal(data, &t) != nil {
			debugTags("miss %s read %s (missing or damaged)", path, file)
			b.tagMu.Lock()
			b.tagMiss = append(b.tagMiss, path)
			b.tagMu.Unlock()
			return nil
		}
		debugTags("read %s key %s: %d tags %s", path, key, len(t), t.Hash())
		return t
	}
	t := cg.ComputeEscTags(sp)
	debugTags("computed %s key %s: %d tags %s", path, key, len(t), t.Hash())
	if data, err := json.Marshal(t); err == nil {
		_ = rootdir.WriteEntry(file, data) // a failed write only costs a recomputation
	}
	return t
}

// tagSourceNext is tagSource for the next try: this try's and its misses.
func (b *build) tagSourceNext() map[string]bool {
	out := maps.Clone(b.tagSource)
	if out == nil {
		out = map[string]bool{}
	}
	for _, p := range b.tagMiss {
		out[p] = true
	}
	return out
}

func (b *build) escTagsPath(key string) string {
	return filepath.Join(b.typesCache(), "esc", key+".json")
}

// importTagsKey is the part of p's module key that comes from the escape
// tags of the packages it imports.
func (b *build) importTagsKey(p *packages.Package) string {
	if b.escHash == nil {
		return ""
	}
	paths := make([]string, 0, len(p.Imports))
	for path := range p.Imports {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var sb strings.Builder
	sb.WriteString("\nesc")
	for _, path := range paths {
		sb.WriteString(" " + path + "=" + b.escHash[p.Imports[path].PkgPath])
	}
	return sb.String()
}

// moduleTagKeys returns, per package, importTagsKey; nil when tags are off.
func (b *build) moduleTagKeys(lp *loader.Program, pkgs []*ssa.Package) []string {
	if b.escHash == nil {
		return nil
	}
	byPath := map[string]*packages.Package{}
	for _, p := range lp.All {
		byPath[p.PkgPath] = p
	}
	out := make([]string, len(pkgs))
	for i, sp := range pkgs {
		if p := byPath[sp.Pkg.Path()]; p != nil {
			out[i] = b.importTagsKey(p)
		}
	}
	return out
}

// escHeader starts the line of a cached module that holds the hash of the
// escape tags of its imports the module was built against. It is in the
// module file itself, so that another build that writes the module with
// other tags replaces module and tags together (by a rename).
const escHeader = "// marmot esc "

// escSum is the hash in the escHeader line of package i's module, or ""
// when the build has no tags for it.
func (b *build) escSum(i int) string {
	if b.tagKeys == nil || i >= len(b.tagKeys) || b.tagKeys[i] == "" {
		return ""
	}
	h := sha256.Sum256([]byte(b.tagKeys[i]))
	return hex.EncodeToString(h[:12])
}

// tagsMatch reports whether the cached module of package i, whose escHeader
// line holds esc, was built against the escape tags its imports have now.
func (b *build) tagsMatch(i int, esc string) bool {
	if b.tagKeys == nil || i >= len(b.tagKeys) {
		return true
	}
	return esc == b.escSum(i)
}

// textKey is the key of the text of package i's module, or of a part of
// it, for the backend's caches: the package key k with the module text
// version and the escape tags. A module built against other tags has
// other text, so it must not find the objects of the first.
func (b *build) textKey(i int, k string) string {
	s := k + "-" + moduleTextVersion
	if e := b.escSum(i); e != "" {
		s += "-e" + e
	}
	return s
}

// debugTags appends a line to $MARMOT_DEBUG_TAGS (debugging aid).
func debugTags(format string, args ...any) {
	f := os.Getenv("MARMOT_DEBUG_TAGS")
	if f == "" {
		return
	}
	if w, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintf(w, format+"\n", args...)
		w.Close()
	}
}

// checkEscTags reports MARMOT_CHECK_ESC_TAGS=1: the build loads every
// package from source (cached modules are still used) and checks its escape
// tags (checkTagsSound).
func checkEscTags() bool { return os.Getenv("MARMOT_CHECK_ESC_TAGS") == "1" }

// checkTagsSound is MARMOT_CHECK_ESC_TAGS=1: it analyses the program again as
// a whole (every body visible, no tags) and fails when the separate build
// says that a parameter does not escape where the whole program says it
// may.
func checkTagsSound(cg *codegen.Program, lp *loader.Program, pkgs []*ssa.Package, files map[*types.Package][]*ast.File, opts codegen.Options) error {
	opts.Separate, opts.Facts, opts.AllocReport = false, nil, nil
	whole, err := codegen.NewProgram(lp.SSA, pkgs, files, opts)
	if err != nil {
		return err
	}
	bad := cg.CheckTagsSound(whole)
	if len(bad) == 0 {
		return nil
	}
	n := len(bad)
	if n > 20 {
		bad = append(bad[:20], fmt.Sprintf("and %d more", n-20))
	}
	return fmt.Errorf("internal error: escape tags say that %d parameters do not escape, but they escape in the whole program. This is a compiler bug. Report it with this list:\n%s", n, strings.Join(bad, "\n"))
}
