package wasmfile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Method pruning at the link of a separate build (MARMOT_PRUNE_METHODS=1).
// Each Go object holds its facts in the data symbol PruneFactsSymbol: the
// interface methods its code calls ("name<TAB>mtyp symbol"), "ke" when it
// can reach a reflect method lookup and "rc" for reflect.Value.Call
// (codegen prunefacts.go). PruneMethods reads the facts of all objects and
// drops, in every object, the function relocations of method table entries
// and itab slots whose method no object calls through an interface. The
// entries become nil, as a whole-program build leaves them, and
// wasm-ld --gc-sections drops the code nothing else references.

// PruneFactsSymbol is the data symbol of an object's facts.
const PruneFactsSymbol = "marmot.prune.facts"

const pruneFactsHeader = "marmot.prune.v1"

// Layout of the wasm32 method table entry {name string, mtyp, ifn}: a
// string is {ptr, i64 len}.
const (
	methodEntrySize = 24
	methodNameOff   = 0
	methodLenOff    = 8
	methodTypOff    = 16
	methodFnOff     = 20
	itabFunsOff     = 16 // itab {iface, type, i32, i32, [n]fn}

	relocTableIndexI32 = 2
)

// PruneStats says what PruneMethods did.
type PruneStats struct {
	Skip      string // why the objects are unchanged ("" when pruned)
	Entries   int    // method table entries and itab slots made nil
	DeadFuncs int    // methods that lost every table reference
}

type pSym struct {
	kind     byte
	flags    uint64
	name     string
	seg, off int // a defined data symbol
	size     int
	defined  bool
}

type pReloc struct {
	typ    byte
	off    int
	sym    int
	addend int64
}

type pObj struct {
	ss      []Section
	dataSec int
	relSec  int
	segs    [][2]int
	syms    []pSym
	relocs  []pReloc
	at      map[int]int // relocation offset -> index in relocs
}

// symStart is where data symbol s starts in the data section.
func (o *pObj) symStart(s pSym) int { return o.segs[s.seg][0] + s.off }

// PruneMethods returns the objects with the method table and itab entries
// of uncalled methods cut, or the objects unchanged with stats.Skip set
// when it cannot decide safely: a Go object without facts, an rc fact, or a
// layout it does not know.
func PruneMethods(objs [][]byte) ([][]byte, PruneStats, error) {
	var st PruneStats
	ps := make([]*pObj, len(objs))
	for i, b := range objs {
		o, err := parsePruneObj(b)
		if err != nil {
			return objs, PruneStats{Skip: fmt.Sprintf("object %d: %v", i, err)}, nil
		}
		ps[i] = o
	}
	// Strings by symbol: a table may name a string another object defines.
	type ref struct {
		o     *pObj
		start int
		size  int
	}
	data := map[string]ref{}
	for _, o := range ps {
		if o == nil {
			continue
		}
		for _, s := range o.syms {
			if s.kind == symData && s.defined && o.dataSec >= 0 {
				if _, ok := data[s.name]; !ok {
					data[s.name] = ref{o, o.symStart(s), s.size}
				}
			}
		}
	}
	keys := map[string]bool{}
	ke := false
	for i, o := range ps {
		if o == nil {
			continue
		}
		var facts *pSym
		goObj := false
		for j, s := range o.syms {
			if s.kind != symData || !s.defined {
				continue
			}
			switch {
			case s.name == PruneFactsSymbol:
				facts = &o.syms[j]
			case isMethodTable(s.name), strings.HasPrefix(s.name, "itab:"):
				goObj = true
			}
		}
		if facts == nil {
			if goObj {
				return objs, PruneStats{Skip: fmt.Sprintf("object %d has method tables and no facts", i)}, nil
			}
			continue
		}
		start := o.symStart(*facts)
		text := string(o.ss[o.dataSec].Data[start : start+facts.size])
		lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
		if lines[0] != pruneFactsHeader {
			return objs, PruneStats{Skip: fmt.Sprintf("object %d: facts %q", i, lines[0])}, nil
		}
		for _, l := range lines[1:] {
			switch l {
			case "ke":
				ke = true
			case "rc":
				return objs, PruneStats{Skip: "reflect.Value.Call (rc)"}, nil
			default:
				keys[l] = true
			}
		}
	}
	// Each method table entry decides its function; a function stays when
	// any entry that names it is live.
	seen := map[string]bool{}
	live := map[string]bool{}
	for i, o := range ps {
		if o == nil {
			continue
		}
		d := o.ss[o.dataSec].Data
		for _, s := range o.syms {
			if s.kind != symData || !s.defined || !isMethodTable(s.name) {
				continue
			}
			if s.size%methodEntrySize != 0 {
				return objs, PruneStats{Skip: fmt.Sprintf("object %d: %s has %d bytes", i, s.name, s.size)}, nil
			}
			for e := o.symStart(s); e < o.symStart(s)+s.size; e += methodEntrySize {
				fn, ok := o.relocAt(e + methodFnOff)
				if !ok {
					continue // nil already
				}
				nm, ok1 := o.relocAt(e + methodNameOff)
				mt, ok2 := o.relocAt(e + methodTypOff)
				if !ok1 || !ok2 || fn.typ != relocTableIndexI32 {
					return objs, PruneStats{Skip: fmt.Sprintf("object %d: entry of %s", i, s.name)}, nil
				}
				n := int(binary.LittleEndian.Uint64(d[e+methodLenOff:]))
				r, ok := data[o.syms[nm.sym].name]
				if !ok || nm.addend < 0 || int(nm.addend)+n > r.size {
					return objs, PruneStats{Skip: fmt.Sprintf("object %d: method name of %s", i, s.name)}, nil
				}
				name := string(r.o.ss[r.o.dataSec].Data[r.start+int(nm.addend) : r.start+int(nm.addend)+n])
				f := o.syms[fn.sym].name
				if f == "" {
					return objs, PruneStats{Skip: fmt.Sprintf("object %d: unnamed method in %s", i, s.name)}, nil
				}
				seen[f] = true
				if keys[name+"\t"+o.syms[mt.sym].name] || ke && exported(name) {
					live[f] = true
				}
			}
		}
	}
	dead := map[string]bool{}
	for f := range seen {
		if !live[f] {
			dead[f] = true
		}
	}
	st.DeadFuncs = len(dead)
	out := make([][]byte, len(objs))
	for i, o := range ps {
		out[i] = objs[i]
		if o == nil || len(dead) == 0 {
			continue
		}
		cut := map[int]bool{}
		for _, s := range o.syms {
			if s.kind != symData || !s.defined {
				continue
			}
			start, end := o.symStart(s), o.symStart(s)+s.size
			var slot func(off int) bool
			switch {
			case isMethodTable(s.name):
				slot = func(off int) bool { return (off-start)%methodEntrySize == methodFnOff }
			case strings.HasPrefix(s.name, "itab:"):
				slot = func(off int) bool { return off-start >= itabFunsOff && (off-start-itabFunsOff)%4 == 0 }
			default:
				continue
			}
			for off := start; off < end; off++ {
				if r, ok := o.relocAt(off); ok && r.typ == relocTableIndexI32 && slot(off) && dead[o.syms[r.sym].name] {
					cut[off] = true
				}
			}
		}
		if len(cut) == 0 {
			continue
		}
		st.Entries += len(cut)
		out[i] = o.rewrite(cut)
	}
	return out, st, nil
}

func isMethodTable(name string) bool {
	return strings.HasPrefix(name, "type:") && strings.HasSuffix(name, ".methods")
}

// exported: a method name without a package qualifier that starts with an
// upper case letter (methodName qualifies unexported names).
func exported(name string) bool {
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

func (o *pObj) relocAt(off int) (pReloc, bool) {
	i, ok := o.at[off]
	if !ok {
		return pReloc{}, false
	}
	return o.relocs[i], true
}

// rewrite drops the relocations at the offsets in cut and zeroes their
// four bytes; nothing moves.
func (o *pObj) rewrite(cut map[int]bool) []byte {
	ss := make([]Section, len(o.ss))
	copy(ss, o.ss)
	d := append([]byte(nil), ss[o.dataSec].Data...)
	for off := range cut {
		copy(d[off:off+4], []byte{0, 0, 0, 0})
	}
	ss[o.dataSec].Data = d
	var rel []byte
	rel = appendName(rel, "reloc.DATA")
	rel = appendUleb(rel, uint64(o.dataSec))
	rel = appendUleb(rel, uint64(len(o.relocs)-len(cut)))
	for _, r := range o.relocs {
		if cut[r.off] {
			continue
		}
		rel = append(rel, r.typ)
		rel = appendUleb(rel, uint64(r.off))
		rel = appendUleb(rel, uint64(r.sym))
		if relocHasAddend(r.typ) {
			rel = appendSleb(rel, r.addend)
		}
	}
	ss[o.relSec].Data = rel
	return Encode(ss)
}

func relocHasAddend(t byte) bool {
	switch t {
	case 3, 4, 5, 8, 9, 11, 14, 15, 16, 17, 21, 22, 23, 25:
		return true
	}
	return false
}

// parsePruneObj reads what PruneMethods needs from a relocatable object;
// nil for an object without data relocations (nothing to cut).
func parsePruneObj(b []byte) (*pObj, error) {
	ss, err := Parse(b)
	if err != nil {
		return nil, err
	}
	o := &pObj{ss: ss, dataSec: -1, relSec: -1, at: map[int]int{}}
	var funcImports []string
	link := -1
	for i, s := range ss {
		switch {
		case s.ID == secImport:
			if funcImports, err = importedFuncs(s.Data); err != nil {
				return nil, fmt.Errorf("import section: %v", err)
			}
		case s.ID == secData:
			o.dataSec = i
			if o.segs, err = dataSegments(s.Data); err != nil {
				return nil, fmt.Errorf("data section: %v", err)
			}
		case s.Name() == "linking":
			link = i
		case s.Name() == "reloc.DATA":
			o.relSec = i
		}
	}
	if o.dataSec < 0 || o.relSec < 0 || link < 0 {
		return nil, nil
	}
	if o.syms, err = pruneSyms(ss[link].Data, funcImports); err != nil {
		return nil, fmt.Errorf("linking section: %v", err)
	}
	r := &rd{b: ss[o.relSec].Data}
	r.name()
	if int(r.u()) != o.dataSec {
		return nil, errors.New("reloc.DATA is not for the data section")
	}
	for n := r.u(); n > 0 && r.err == nil; n-- {
		x := pReloc{typ: r.byte(), off: int(r.u()), sym: int(r.u())}
		if relocHasAddend(x.typ) {
			x.addend = r.sleb()
		} else if x.typ > 26 {
			return nil, fmt.Errorf("relocation type %d", x.typ)
		}
		if x.sym >= len(o.syms) {
			return nil, fmt.Errorf("relocation against symbol %d of %d", x.sym, len(o.syms))
		}
		if x.off+4 > len(ss[o.dataSec].Data) {
			return nil, fmt.Errorf("relocation at %d", x.off)
		}
		o.at[x.off] = len(o.relocs)
		o.relocs = append(o.relocs, x)
	}
	if r.err != nil {
		return nil, r.err
	}
	for _, s := range o.syms {
		if s.kind == symData && s.defined && (s.seg >= len(o.segs) || o.segs[s.seg][0]+s.off+s.size > o.segs[s.seg][1]) {
			return nil, fmt.Errorf("data symbol %s out of its segment", s.name)
		}
	}
	return o, nil
}

// importedFuncs returns the field names of the function imports in order.
func importedFuncs(b []byte) ([]string, error) {
	r := &rd{b: b}
	var fs []string
	for n := r.u(); n > 0 && r.err == nil; n-- {
		r.name()
		field := r.name()
		switch k := r.byte(); k {
		case 0:
			r.u()
			fs = append(fs, field)
		case 1: // table: reference type, limits
			r.byte()
			r.limits()
		case 2:
			r.limits()
		case 3:
			r.byte()
			r.byte()
		case 4:
			r.byte()
			r.u()
		default:
			return nil, fmt.Errorf("import kind %d", k)
		}
	}
	return fs, r.err
}

// pruneSyms returns the symbol table of a linking section, with the names
// of undefined functions taken from their imports.
func pruneSyms(b []byte, funcImports []string) ([]pSym, error) {
	r := &rd{b: b}
	r.name()
	if v := r.u(); v != linkingVersion {
		return nil, fmt.Errorf("version %d", v)
	}
	var syms []pSym
	for r.i < len(r.b) && r.err == nil {
		kind, n := r.byte(), int(r.u())
		end := r.i + n
		if kind == subSymbolTable {
			for c := r.u(); c > 0 && r.err == nil; c-- {
				s := pSym{kind: r.byte(), flags: r.u()}
				s.defined = s.flags&symUndefined == 0
				switch s.kind {
				case 0, 2, 4, 5: // function, global, tag, table
					idx := int(r.u())
					if s.defined || s.flags&0x40 != 0 {
						s.name = r.name()
					} else if s.kind == 0 && idx < len(funcImports) {
						s.name = funcImports[idx]
					}
				case symData:
					s.name = r.name()
					if s.defined {
						s.seg, s.off, s.size = int(r.u()), int(r.u()), int(r.u())
					}
				case 3:
					r.u()
				default:
					return nil, fmt.Errorf("symbol kind %d", s.kind)
				}
				syms = append(syms, s)
			}
		}
		if end > len(r.b) {
			r.fail()
		}
		r.i = min(end, len(r.b))
	}
	return syms, r.err
}

func (r *rd) limits() {
	if f := r.byte(); f&1 != 0 {
		r.u()
		r.u()
	} else {
		r.u()
	}
}

func (r *rd) sleb() int64 {
	var v int64
	var shift uint
	for r.err == nil {
		c := r.byte()
		v |= int64(c&0x7f) << shift
		shift += 7
		if c&0x80 == 0 {
			if shift < 64 && c&0x40 != 0 {
				v |= -1 << shift
			}
			return v
		}
		if shift >= 64 {
			r.fail()
		}
	}
	return 0
}

func appendSleb(b []byte, v int64) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v == 0 && c&0x40 == 0 || v == -1 && c&0x40 != 0 {
			return append(b, c)
		}
		b = append(b, c|0x80)
	}
}
