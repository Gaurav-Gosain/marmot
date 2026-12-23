package wasmfile

import (
	"bytes"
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
	Obj       int    // the object the skip is about, or -1
	Entries   int    // relocations cut: method table, tfns, mexprs and itab entries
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
	at      map[int]int     // relocation offset -> index in relocs
	byName  map[string]pSym // defined data symbols
}

// symStart is where data symbol s starts in the data section.
func (o *pObj) symStart(s pSym) int { return o.segs[s.seg][0] + s.off }

func skip(i int, format string, args ...any) PruneStats {
	return PruneStats{Skip: fmt.Sprintf(format, args...), Obj: i}
}

// PruneMethods returns the objects with the entries of uncalled methods
// cut, or the objects unchanged with stats.Skip set when it cannot decide
// safely: a Go object without facts, or a layout it does not know.
//
// module[i] names the module of object i: the backend splits a large
// module into groups, and only one group keeps the module's facts. A Go
// object without facts is covered by the facts of its module's other
// groups, and a module with method tables and no facts in any of its
// objects stops the pass. With module nil, each object is its own module.
//
// A method table entry i of type T is live when an object calls its name
// and signature through an interface, or with ke when the name is
// exported (methodLive of a whole-program build). A dead entry loses its
// function (T.methods), its method value wrapper (T.tfns, with rc) and
// its method expression (T.mexprs, with ke or rc). An itab slot loses its
// function when no live entry names that function.
// factsStart starts the facts in any symbol (pruneFactsHeader).
var factsStart = []byte(pruneFactsHeader + "\n")

func PruneMethods(objs [][]byte, module []int) ([][]byte, PruneStats, error) {
	if module != nil && len(module) != len(objs) {
		return nil, PruneStats{}, fmt.Errorf("prune methods: %d objects and %d module numbers", len(objs), len(module))
	}
	mod := func(i int) int {
		if module == nil {
			return i
		}
		return module[i]
	}
	st := PruneStats{Obj: -1}
	ps := make([]*pObj, len(objs))
	for i, b := range objs {
		o, err := parsePruneObj(b)
		if err != nil {
			return objs, skip(i, "%v", err), nil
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
			if s.kind == symData && s.defined {
				if _, ok := data[s.name]; !ok {
					data[s.name] = ref{o, o.symStart(s), s.size}
				}
			}
		}
	}
	keys := map[string]bool{}
	ke := false
	bare := map[int]int{}      // module -> its first Go object
	hasFacts := map[int]bool{} // modules with facts
	for i, o := range ps {
		if o == nil {
			continue
		}
		facts, goObj := 0, false
		for _, s := range o.syms {
			if s.kind != symData || !s.defined {
				continue
			}
			start := o.symStart(s)
			d := o.ss[o.dataSec].Data[start : start+s.size]
			switch {
			case s.name == PruneFactsSymbol || strings.HasPrefix(s.name, PruneFactsSymbol+".") || bytes.HasPrefix(d, factsStart):
				// Modules merged into one object keep one facts symbol each.
				// The backend's split names local constants by their
				// contents (.k<hash>), so the facts of a split module are
				// found by their header, not by name.
				facts++
				text := string(d)
				lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
				if lines[0] != pruneFactsHeader {
					return objs, skip(i, "facts %q", lines[0]), nil
				}
				for _, l := range lines[1:] {
					switch l {
					case "ke":
						ke = true
					case "rc": // the tfns entries follow their methods
					default:
						keys[l] = true
					}
				}
			case isMethodTable(s.name), strings.HasPrefix(s.name, "itab:"):
				goObj = true
			}
		}
		m := mod(i)
		if facts > 0 {
			hasFacts[m] = true
		}
		if _, ok := bare[m]; goObj && !ok {
			bare[m] = i
		}
	}
	first := -1
	for m, i := range bare {
		if !hasFacts[m] && (first < 0 || i < first) {
			first = i
		}
	}
	if first >= 0 {
		return objs, skip(first, "method tables and no facts in its module"), nil
	}
	// The live entries of each method table, and the functions that some
	// live entry names.
	deadAt := make([]map[string][]bool, len(ps)) // per object: table -> dead entries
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
				return objs, skip(i, "%s has %d bytes", s.name, s.size), nil
			}
			n := s.size / methodEntrySize
			base := strings.TrimSuffix(s.name, ".methods")
			if t, ok := o.byName[base+".tfns"]; ok && t.size != 4*n {
				return objs, skip(i, "%s.tfns has %d bytes for %d methods", base, t.size, n), nil
			}
			if t, ok := o.byName[base+".mexprs"]; ok && t.size != 8*n {
				return objs, skip(i, "%s.mexprs has %d bytes for %d methods", base, t.size, n), nil
			}
			dead := make([]bool, n)
			for k := range n {
				e := o.symStart(s) + k*methodEntrySize
				fn, ok := o.relocAt(e + methodFnOff)
				if !ok {
					continue // nil already
				}
				nm, ok1 := o.relocAt(e + methodNameOff)
				mt, ok2 := o.relocAt(e + methodTypOff)
				if !ok1 || !ok2 || fn.typ != relocTableIndexI32 {
					return objs, skip(i, "entry %d of %s", k, s.name), nil
				}
				ln := binary.LittleEndian.Uint64(d[e+methodLenOff:])
				r, ok := data[o.syms[nm.sym].name]
				if !ok || nm.addend < 0 || nm.addend > int64(r.size) || ln > uint64(r.size)-uint64(nm.addend) {
					return objs, skip(i, "method name of entry %d of %s", k, s.name), nil
				}
				start := r.start + int(nm.addend)
				name := string(r.o.ss[r.o.dataSec].Data[start : start+int(ln)])
				f := o.syms[fn.sym].name
				if f == "" {
					return objs, skip(i, "unnamed method in %s", s.name), nil
				}
				seen[f] = true
				if keys[name+"\t"+o.syms[mt.sym].name] || ke && exported(name) {
					live[f] = true
				} else {
					dead[k] = true
				}
			}
			if deadAt[i] == nil {
				deadAt[i] = map[string][]bool{}
			}
			deadAt[i][base] = dead
		}
	}
	for f := range seen {
		if !live[f] {
			st.DeadFuncs++
		}
	}
	out := make([][]byte, len(objs))
	for i, o := range ps {
		out[i] = objs[i]
		if o == nil {
			continue
		}
		cut := map[int]bool{}
		at := func(off int) {
			if _, ok := o.relocAt(off); ok {
				cut[off] = true
			}
		}
		for base, dead := range deadAt[i] {
			for k, x := range dead {
				if !x {
					continue
				}
				at(o.symStart(o.byName[base+".methods"]) + k*methodEntrySize + methodFnOff)
				if t, ok := o.byName[base+".tfns"]; ok {
					at(o.symStart(t) + 4*k)
				}
				if t, ok := o.byName[base+".mexprs"]; ok {
					at(o.symStart(t) + 8*k)
					at(o.symStart(t) + 8*k + 4)
				}
			}
		}
		for _, s := range o.syms {
			if s.kind != symData || !s.defined || !strings.HasPrefix(s.name, "itab:") {
				continue
			}
			start := o.symStart(s)
			for off := start + itabFunsOff; off+4 <= start+s.size; off += 4 {
				if r, ok := o.relocAt(off); ok && r.typ == relocTableIndexI32 {
					if f := o.syms[r.sym].name; seen[f] && !live[f] {
						cut[off] = true
					}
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
// nil for an object without data or a symbol table. An object without data
// relocations has nothing to cut, but its facts and strings still count:
// a group the backend split off a module may hold only the module's facts.
func parsePruneObj(b []byte) (*pObj, error) {
	ss, err := Parse(b)
	if err != nil {
		return nil, err
	}
	o := &pObj{ss: ss, dataSec: -1, relSec: -1, at: map[int]int{}, byName: map[string]pSym{}}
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
	if o.dataSec < 0 || link < 0 {
		return nil, nil
	}
	if o.syms, err = pruneSyms(ss[link].Data, funcImports); err != nil {
		return nil, fmt.Errorf("linking section: %v", err)
	}
	if o.relSec < 0 {
		return o, o.checkSyms()
	}
	r := &rd{b: ss[o.relSec].Data}
	r.name()
	if r.u() != uint64(o.dataSec) {
		return nil, errors.New("reloc.DATA is not for the data section")
	}
	for n := r.u(); n > 0 && r.err == nil; n-- {
		x := pReloc{typ: r.byte(), off: r.index(), sym: r.index()}
		if relocHasAddend(x.typ) {
			x.addend = r.sleb()
		} else if x.typ > 26 {
			return nil, fmt.Errorf("relocation type %d", x.typ)
		}
		if x.sym >= len(o.syms) {
			return nil, fmt.Errorf("relocation against symbol %d of %d", x.sym, len(o.syms))
		}
		if x.off > len(ss[o.dataSec].Data)-4 {
			return nil, fmt.Errorf("relocation at %d", x.off)
		}
		o.at[x.off] = len(o.relocs)
		o.relocs = append(o.relocs, x)
	}
	if r.err != nil {
		return nil, r.err
	}
	return o, o.checkSyms()
}

// checkSyms checks that each defined data symbol lies in its segment and
// indexes them by name.
func (o *pObj) checkSyms() error {
	for _, s := range o.syms {
		if s.kind == symData && s.defined {
			if s.seg >= len(o.segs) {
				return fmt.Errorf("data symbol %s out of its segment", s.name)
			}
			seg := o.segs[s.seg]
			if s.size > seg[1]-seg[0]-s.off {
				return fmt.Errorf("data symbol %s out of its segment", s.name)
			}
			o.byName[s.name] = s
		}
	}
	return nil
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
		kind := r.byte()
		body := rd{b: r.payload()}
		if kind == subSymbolTable {
			for c := body.u(); c > 0 && body.err == nil; c-- {
				s := pSym{kind: body.byte(), flags: body.u()}
				s.defined = s.flags&symUndefined == 0
				switch s.kind {
				case 0, 2, 4, 5: // function, global, tag, table
					idx := body.index()
					if s.defined || s.flags&0x40 != 0 {
						s.name = body.name()
					} else if s.kind == 0 && idx < len(funcImports) {
						s.name = funcImports[idx]
					}
				case symData:
					s.name = body.name()
					if s.defined {
						s.seg, s.off, s.size = body.index(), body.index(), body.index()
					}
				case 3:
					body.u()
				default:
					return nil, fmt.Errorf("symbol kind %d", s.kind)
				}
				syms = append(syms, s)
			}
		}
		if body.err != nil {
			return nil, body.err
		}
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
