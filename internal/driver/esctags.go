package driver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"github.com/Gaurav-Gosain/marmot/internal/loader"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

// escapeTags gives code generation the escape tags of every package
// (codegen/esctags.go) in an incremental build with the tags on: computed
// for the packages loaded from source and cached under their export key,
// read from the cache for the others (none when absent: their callees then
// escape). The hashes go into the module keys of importers (packageKeys).
func (b *build) escapeTags(lp *loader.Program, cg *codegen.Program, pkgs []*ssa.Package) {
	if !b.incr || !codegen.EscTagsOn() {
		return
	}
	byPath := map[string]*packages.Package{}
	for _, p := range lp.All {
		byPath[p.PkgPath] = p
	}
	tags := make([]codegen.EscTags, len(pkgs))
	eachParallel(len(pkgs), func(i int) {
		path := pkgs[i].Pkg.Path()
		ip := lp.Incremental[path]
		if ip == nil || ip.Key == "" || byPath[path] == nil {
			if os.Getenv("MARMOT_DEBUG_TAGS") != "" {
				debugTags("none %s ip=%v key=%v all=%v", path, ip != nil, ip != nil && ip.Key != "", byPath[path] != nil)
			}
			return
		}
		file := b.escTagsPath(ip.Key)
		if !ip.FromSource {
			data, err := os.ReadFile(file)
			if err != nil && os.Getenv("MARMOT_DEBUG_TAGS") != "" {
				debugTags("none %s read %v", path, err)
			}
			if err == nil {
				var t codegen.EscTags
				if json.Unmarshal(data, &t) == nil {
					tags[i] = t
				}
				debugTags("read %s key %s: %d tags %s", path, ip.Key, len(t), t.Hash())
			}
			return
		}
		t := cg.ComputeEscTags(pkgs[i])
		debugTags("computed %s key %s: %d tags %s", path, ip.Key, len(t), t.Hash())
		if data, err := json.Marshal(t); err == nil {
			_ = os.MkdirAll(filepath.Dir(file), 0o755) // a failed write only costs a recomputation
			_ = loader.WriteAtomic(file, data)
		}
		tags[i] = t
	})
	byPkg := make(map[*ssa.Package]codegen.EscTags, len(pkgs))
	b.escHash = make(map[string]string, len(pkgs))
	for i, sp := range pkgs {
		byPkg[sp] = tags[i]
		b.escHash[sp.Pkg.Path()] = tags[i].Hash()
	}
	cg.SetImportTags(byPkg)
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
