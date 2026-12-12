package goasm

import "strings"

// A reason says why a function or data symbol keeps its package on the
// pure Go files. reasonOK means the importer handles it.
type reason uint8

const (
	reasonOK      reason = iota
	reasonArch           // GOOS/GOARCH without an importer
	reasonABI            // a TEXT symbol defined as ABIInternal
	reasonFrame          // a frame larger than the stack guard allows
	reasonCallsGo        // a call to a function outside the object
	reasonReadsG         // a g load other than the stack check
	reasonReloc          // a relocation type the emitter does not map
	reasonExtern         // a reference to a symbol of another package
	reasonKind           // a data symbol of an unsupported kind (TLS)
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
}

func (r reason) String() string { return reasonText[r] }

// maxFrame bounds args plus locals of an imported function. The stack
// check of the assembler always passes on the fake g, so a frame must stay
// inside one guard page (4 KiB, the smallest page marmot runs on) with a
// margin for the adapter and the return address. A larger frame could
// step over the guard page, so its package falls back.
const maxFrame = 4096 - 512

// Symbol kinds of cmd/internal/objabi (symkind.go), Go 1.27.
const (
	kText      = 1
	kRodata    = 3
	kNoptrdata = 5
	kData      = 7
	kBss       = 9
	kNoptrbss  = 10
	kTLSbss    = 11
)

// symVerdict is the classification of one defined symbol: a row of a
// flat table parallel to nothing; sym is the Object symbol id.
type symVerdict struct {
	sym   int32
	why   reason
	reloc int32 // the relocation row that decided why, or -1
}

// classify decides for each defined, non-aux symbol of o whether the
// importer can take it. pkg is the import path the object was assembled
// for, global reports whether a name is a package-level Go variable of
// pkg. It returns the rows and the first rejecting row, or -1.
func classify(o *Object, pkg string, global func(name string) bool) ([]symVerdict, int) {
	var amd64 bool
	switch {
	case o.goarch == "amd64" && o.goos == "linux":
		amd64 = true
	case o.goarch == "arm64" && (o.goos == "linux" || o.goos == "darwin"):
	default:
		return []symVerdict{{sym: -1, why: reasonArch, reloc: -1}}, 0
	}
	rows := make([]symVerdict, 0, len(o.syms))
	first := -1
	prefix := pkg + "."
	for id := range o.syms {
		s := &o.syms[id]
		if !s.def || s.aux {
			continue
		}
		v := symVerdict{sym: int32(id), reloc: -1}
		switch s.kind {
		case kText:
			v.why, v.reloc = o.classifyText(int32(id), amd64, prefix, global)
		case kRodata, kNoptrdata, kData, kBss, kNoptrbss:
			v.why, v.reloc = o.classifyRelocs(int32(id), amd64, prefix, global, false)
		default:
			v.why = reasonKind
		}
		if v.why != reasonOK && first < 0 {
			first = len(rows)
		}
		rows = append(rows, v)
	}
	return rows, first
}

func (o *Object) classifyText(id int32, amd64 bool, prefix string, global func(string) bool) (reason, int32) {
	s := &o.syms[id]
	if s.abi != 0 && s.abi != symABIStatic {
		return reasonABI, -1
	}
	args, locals, ok := o.frame(id)
	if !ok || uint64(args)+uint64(locals) > maxFrame {
		return reasonFrame, -1
	}
	return o.classifyRelocs(id, amd64, prefix, global, true)
}

// classifyRelocs checks every relocation of symbol id: its type must map
// to an ELF or Mach-O relocation and its target must be in the object, a
// Go variable of the package, or the stack check (morestack and, on
// amd64, one TLS load of g in a function without NOSPLIT).
func (o *Object) classifyRelocs(id int32, amd64 bool, prefix string, global func(string) bool, text bool) (reason, int32) {
	s := &o.syms[id]
	tls := 0
	for ri := s.relocLo; ri < s.relocHi; ri++ {
		r := &o.relocs[ri]
		if !relocOK(r.typ, amd64) {
			return reasonReloc, int32(ri)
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
		t := &o.syms[r.sym]
		if t.def {
			continue
		}
		name := o.name(r.sym)
		call := r.typ == rCALL || r.typ == rCALLARM64
		switch {
		case strings.HasPrefix(name, "runtime.morestack"):
			if !call || s.flag&symFlagNoSplit != 0 {
				return reasonCallsGo, int32(ri)
			}
		case call:
			return reasonCallsGo, int32(ri)
		case strings.HasPrefix(name, prefix) && global(name):
		default:
			return reasonExtern, int32(ri)
		}
	}
	return reasonOK, -1
}

func relocOK(t uint16, amd64 bool) bool {
	if amd64 {
		switch t {
		case rADDR, rCALL, rCALLIND, rPCREL, rTLS_LE, rTLS_IE, rGOTPCREL:
			return true
		}
		return false
	}
	switch t {
	case rADDR, rADDRARM64, rCALLARM64, rCALLIND, rARM64_GOTPCREL, rARM64_GOT, rARM64_PCREL,
		rARM64_PCREL_LDST8, rARM64_PCREL_LDST16, rARM64_PCREL_LDST32, rARM64_PCREL_LDST64,
		rARM64_LDST8, rARM64_LDST16, rARM64_LDST32, rARM64_LDST64, rARM64_LDST128:
		return true
	}
	return false
}
