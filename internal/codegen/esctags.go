package codegen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"sort"

	"golang.org/x/tools/go/ssa"
)

// Escape tags: per function, which parameters may escape it, as gc's
// parameter tags in export data. In separate compilation an analysis may
// not read another package's bodies (sameUnit), so a value passed to a
// function of another package used to escape. Each package computes tags
// for its functions from its own bodies and the tags of its imports, as gc
// does: the driver computes them in dependency order (AddImportTags), and
// its importers read them. (With one level of tags, bytes.Index kept its
// arguments: it calls internal/bytealg.)
//
// A tag changes code of every importer, so it is part of their module key
// (driver/stamp.go). The driver caches the tags of a package next to its
// export data, keyed by the same key and the tags of its imports.
//
// On unless MARMOT_ESCAPE_SUMMARY=0 or MARMOT_XPKG_ESCAPE=0 (lifetime switches).
// MARMOT_CHECK_TAGS=1 makes a missing tag of a function in a package that
// has tags a build failure (tests).

// EscTags maps a function's symbol to its tag: bit i set when parameter i
// may escape; bit 32+i set when parameter i leaves only through the
// results. Functions with more than 32 parameters get no tag.
type EscTags map[string]uint64

// EscTagsOn reports whether builds use escape tags.
func EscTagsOn() bool { return optEscSummary && optXPkgEscape }

var checkTags = os.Getenv("MARMOT_CHECK_TAGS") == "1"

// ComputeEscTags returns the tags of the functions pkg owns, from pkg's
// bodies and the tags AddImportTags gave for its imports (a call into a
// package without tags escapes). Call it after the tags of pkg's imports
// are added and before SetImportTags. Calls for different packages may run
// at once.
func (p *Program) ComputeEscTags(pkg *ssa.Package) EscTags {
	if p.tagsFinal {
		panic("codegen: ComputeEscTags after SetImportTags")
	}
	out := EscTags{}
	for _, fn := range p.byPkg[pkg] {
		// Body-less functions (assembly, the C core) are tagged too:
		// paramEscapes knows them as escaping unless //go:noescape.
		// Parameters as call arguments count them: the receiver first. A
		// body-less function has no Params, only its signature.
		n := fn.Signature.Params().Len()
		if fn.Signature.Recv() != nil {
			n++
		}
		if n > 32 || fn.TypeParams().Len() > 0 {
			continue
		}
		var t uint64
		for i := 0; i < n; i++ {
			if p.paramEscapes(fn, i) {
				t |= 1 << i
				if optEscapeExt && p.paramToResult(fn, i) {
					t |= 1 << (32 + i)
				}
			}
		}
		out[p.symbol(fn)] = t
		if optROConv {
			// "w:" entries: bit i set when parameter i may be written
			// through (roconv.go). Absent without the switch, so the tags
			// (and importer keys) of default builds do not change.
			var w uint64
			for i := 0; i < n; i++ {
				if p.paramWritten(fn, i) {
					w |= 1 << i
				}
			}
			out["w:"+p.symbol(fn)] = w
		}
	}
	return out
}

// Hash is a stable digest of the tags (module keys of importers).
func (t EscTags) Hash() string {
	if t == nil {
		return "none"
	}
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		fmt.Fprintf(h, "%s %x\n", k, t[k])
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

// AddImportTags makes the tags of pkg known to ComputeEscTags of the
// packages that import it. Safe for concurrent use.
func (p *Program) AddImportTags(pkg *ssa.Package, tags EscTags) {
	p.tagAdd.Lock()
	defer p.tagAdd.Unlock()
	m := map[*ssa.Package]EscTags{}
	if old := p.importTags.Load(); old != nil {
		maps.Copy(m, *old)
	}
	m[pkg] = tags
	p.importTags.Store(&m)
}

// SetImportTags gives the program every package's tags (nil: unknown) for
// code generation. The memoized summaries are dropped: those of a package
// whose tags were computed (ComputeEscTags) did see its imports' tags, but
// code generation reads the final set only.
func (p *Program) SetImportTags(tags map[*ssa.Package]EscTags) {
	p.escMu.Lock()
	p.esc = escapeState{}
	p.wrDone = nil
	p.escMu.Unlock()
	p.tagsFinal = true
	p.importTags.Store(&tags)
}

// tagsOf returns the tags of package o: nil when it has none, and ok false
// when the build uses no tags at all.
func (p *Program) tagsOf(o *ssa.Package) (tags EscTags, ok bool) {
	m := p.importTags.Load()
	if m == nil {
		return nil, false
	}
	return (*m)[o], true
}

// importTag returns fn's tag from its package's tags.
func (p *Program) importTag(fn *ssa.Function) (uint64, bool) {
	o := p.owner[fn]
	if o == nil {
		return 0, false
	}
	tags, _ := p.tagsOf(o)
	if tags == nil {
		return 0, false
	}
	t, ok := tags[p.symbol(fn)]
	if !ok && checkTags && fn.Signature.Params().Len() < 32 && fn.TypeParams().Len() == 0 {
		panic(fmt.Sprintf("codegen: no escape tag for %s in the tags of %s", p.symbol(fn), o.Pkg.Path()))
	}
	return t, ok
}

// CheckTagsSound compares the escape answers of p, a separate build that
// uses escape tags, with those of whole, the same program analysed as a
// whole (driver MARMOT_CHECK_ESC_TAGS). A parameter of a function with a
// body that p says does not escape must not escape in whole. It returns the
// parameters where they disagree, sorted.
func (p *Program) CheckTagsSound(whole *Program) []string {
	var bad []string
	for _, pkg := range p.pkgs {
		for _, fn := range p.byPkg[pkg] {
			if len(fn.Blocks) == 0 {
				continue
			}
			for i, prm := range fn.Params {
				if !p.paramEscapes(fn, i) && whole.paramEscapes(fn, i) {
					bad = append(bad, fmt.Sprintf("%s: parameter %d (%s)", fn, i, prm.Name()))
				}
			}
		}
	}
	sort.Strings(bad)
	return bad
}
