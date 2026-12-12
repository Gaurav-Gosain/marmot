package goasm

import (
	"fmt"
	"strings"
)

// A reason says why a symbol keeps its package on the pure Go files.
// reasonOK means the importer handles it.
type reason uint8

const (
	reasonOK      reason = iota
	reasonArch           // GOOS/GOARCH without an importer
	reasonABI            // a TEXT symbol defined as ABIInternal
	reasonFrame          // a frame larger than the stack guard allows
	reasonCallsGo        // a call to a function outside the package's assembly
	reasonReadsG         // a g load other than the stack check
	reasonReloc          // a relocation type the emitter does not map
	reasonExtern         // a reference to a symbol of another package
	reasonKind           // a data symbol of an unsupported kind
	reasonOrder          // relocations out of offset order or overlapping
)

var reasonText = [...]string{
	reasonOK:      "ok",
	reasonArch:    "no importer for this target",
	reasonABI:     "ABIInternal assembly",
	reasonFrame:   "frame larger than the stack guard",
	reasonCallsGo: "calls Go code",
	reasonReadsG:  "reads g",
	reasonReloc:   "unsupported relocation",
	reasonExtern:  "references another package",
	reasonKind:    "unsupported data kind",
	reasonOrder:   "relocations out of order",
}

func (r reason) String() string { return reasonText[r] }

// maxFrame bounds args plus locals of an imported function. The stack
// check of the assembler always passes on the fake g, so a frame must stay
// inside one guard page (4 KiB, the smallest page marmot runs on) with a
// margin for the trampoline and the return address. A larger frame could
// step over the guard page, so its package falls back.
const maxFrame = 4096 - 512

// MaxFrame is maxFrame for the importer's callers.
const MaxFrame = maxFrame

// ArgsUnknown is the argument size of a TEXT symbol that gives none
// ("$0" without "-args"): gc's objabi.ArgsSizeUnknown. The Go declaration
// gives the size then.
const ArgsUnknown uint32 = 1 << 31

// Symbol kinds of cmd/internal/objabi (symkind.go), Go 1.27.
const (
	kText      = 1
	kRodata    = 3
	kNoptrdata = 5
	kData      = 7
	kNoptrbss  = 10
)

// Package is the assembler objects of one package, one per .s file (as
// go build assembles them), and the index of their global definitions.
type Package struct {
	Path   string
	GOOS   string
	GOARCH string
	objs   []*Object
	defs   map[string]symRef // non-static definitions of all objects
}

// symRef names a symbol of one of the package's objects.
type symRef struct{ obj, sym int32 }

// newPackage indexes the objects of package path.
func newPackage(path string, objs []*Object) (*Package, error) {
	p := &Package{Path: path, objs: objs, defs: map[string]symRef{}}
	for oi, o := range objs {
		if oi == 0 {
			p.GOOS, p.GOARCH = o.goos, o.goarch
		} else if o.goos != p.GOOS || o.goarch != p.GOARCH {
			return nil, fmt.Errorf("goasm: %s: objects for %s/%s and %s/%s", path, p.GOOS, p.GOARCH, o.goos, o.goarch)
		}
		for id := range o.syms {
			s := &o.syms[id]
			if !s.def || s.aux || s.abi == symABIStatic {
				continue
			}
			n := o.name(int32(id))
			if _, dup := p.defs[n]; dup && s.flag&symFlagDupok == 0 {
				return nil, fmt.Errorf("goasm: %s: %s defined twice", path, n)
			}
			p.defs[n] = symRef{int32(oi), int32(id)}
		}
	}
	return p, nil
}

// verdict is the classification of one defined symbol, a row of a flat
// table: obj and sym name it, reloc is the relocation row that decided
// why, or -1.
type verdict struct {
	obj, sym int32
	why      reason
	reloc    int32
}

// Supported reports whether the importer has an emitter for the target.
func Supported(goos, goarch string) bool {
	return goos == "linux" && (goarch == "amd64" || goarch == "arm64")
}

// classify decides for each defined, non-aux symbol of p whether the
// importer can take it. goVar reports whether a name is a package-level
// Go variable of p. It returns the rows and the index of the first
// rejecting row, or -1: one rejection keeps the whole package on its pure
// Go files.
func (p *Package) classify(goVar func(name string) bool) ([]verdict, int) {
	if !Supported(p.GOOS, p.GOARCH) {
		return []verdict{{obj: -1, sym: -1, why: reasonArch, reloc: -1}}, 0
	}
	n := 0
	for _, o := range p.objs {
		n += len(o.syms)
	}
	rows := make([]verdict, 0, n)
	first := -1
	for oi, o := range p.objs {
		for id := range o.syms {
			s := &o.syms[id]
			if !s.def || s.aux {
				continue
			}
			v := verdict{obj: int32(oi), sym: int32(id), reloc: -1}
			switch s.kind {
			case kText:
				v.why, v.reloc = p.classifyText(o, int32(id), goVar)
			case kRodata, kNoptrdata, kData, kNoptrbss:
				v.why, v.reloc = p.classifyRelocs(o, int32(id), goVar, false)
			default:
				// SBSS (pointers written at run time the collector would not
				// see), TLS and the rest.
				v.why = reasonKind
			}
			if v.why != reasonOK && first < 0 {
				first = len(rows)
			}
			rows = append(rows, v)
		}
	}
	return rows, first
}

func (p *Package) classifyText(o *Object, id int32, goVar func(string) bool) (reason, int32) {
	s := &o.syms[id]
	if s.abi != 0 && s.abi != symABIStatic {
		return reasonABI, -1
	}
	args, locals, ok := o.frame(id)
	if args == ArgsUnknown {
		args = 0 // the loader checks the Go declaration's size with the locals
	}
	if !ok || uint64(args)+uint64(locals) > maxFrame {
		return reasonFrame, -1
	}
	return p.classifyRelocs(o, id, goVar, true)
}

// classifyRelocs checks every relocation of symbol id: its type must map
// to an ELF relocation, the fields must be in order inside the symbol, and
// the target must be a definition of the package's assembly, a Go
// variable of the package, or the stack check (morestack and, on amd64,
// one TLS load of g in a function without NOSPLIT).
func (p *Package) classifyRelocs(o *Object, id int32, goVar func(string) bool, text bool) (reason, int32) {
	s := &o.syms[id]
	amd64 := p.GOARCH == "amd64"
	size := int64(s.dataHi - s.dataLo)
	end := int64(0)
	tls := 0
	prefix := p.Path + "."
	for ri := s.relocLo; ri < s.relocHi; ri++ {
		r := &o.relocs[ri]
		w := fieldWidth(r.typ, r.siz, amd64)
		if w < 0 {
			return reasonReloc, int32(ri)
		}
		if w > 0 {
			if int64(r.off) < end || int64(r.off)+int64(w) > size {
				return reasonOrder, int32(ri)
			}
			end = int64(r.off) + int64(w)
		}
		switch r.typ {
		case rTLS_LE, rTLS_IE:
			tls++
			if !text || r.sym >= 0 || tls > 1 || s.flag&symFlagNoSplit != 0 {
				return reasonReadsG, int32(ri)
			}
			continue
		case rCALLIND:
			continue // a marker without a target
		}
		if r.sym < 0 {
			return reasonReloc, int32(ri)
		}
		if o.syms[r.sym].def {
			continue
		}
		name := o.name(r.sym)
		call := r.typ == rCALL || r.typ == rCALLARM64
		if _, ok := p.defs[name]; ok {
			continue
		}
		switch {
		case strings.HasPrefix(name, "runtime.morestack"):
			if !call || !text || s.flag&symFlagNoSplit != 0 {
				return reasonCallsGo, int32(ri)
			}
		case call:
			return reasonCallsGo, int32(ri)
		case strings.HasPrefix(name, prefix) && goVar(name):
		default:
			return reasonExtern, int32(ri)
		}
	}
	return reasonOK, -1
}

// fieldWidth is the number of bytes a relocation of type t and size siz
// rewrites: 0 for a marker, -1 for a type the emitter does not map.
func fieldWidth(t uint16, siz uint8, amd64 bool) int {
	if amd64 {
		switch t {
		case rADDR:
			if siz == 4 || siz == 8 {
				return int(siz)
			}
		case rCALL, rPCREL, rGOTPCREL, rTLS_LE, rTLS_IE:
			if siz == 4 {
				return 4
			}
		case rCALLIND:
			return 0
		}
		return -1
	}
	switch t {
	case rADDR:
		if siz == 4 || siz == 8 {
			return int(siz)
		}
	case rCALLARM64:
		if siz == 4 {
			return 4
		}
	case rADDRARM64, rARM64_GOTPCREL, rARM64_PCREL_LDST8, rARM64_PCREL_LDST16, rARM64_PCREL_LDST32, rARM64_PCREL_LDST64:
		if siz == 8 {
			return 8
		}
	case rCALLIND:
		return 0
	}
	return -1
}
