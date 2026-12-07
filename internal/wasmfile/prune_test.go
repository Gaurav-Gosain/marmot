package wasmfile

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// pruneTestObj builds a relocatable object for type pkg.T with two
// methods, Area (index 0) and perim (index 1): their method table, method
// value wrappers (tfns), method expressions (mexprs), an itab with both,
// and the facts text under factsName (none when facts is nil).
func pruneTestObj(factsName string, facts *string) []byte {
	var imp []byte
	imp = appendUleb(imp, 3)
	imp = appendName(imp, "env")
	imp = appendName(imp, "__linear_memory")
	imp = append(imp, 2, 0, 0)
	for _, f := range []string{"pkg.T.Area", "pkg.T.perim"} {
		imp = appendName(imp, "env")
		imp = appendName(imp, f)
		imp = append(imp, 0, 0) // function of type 0
	}
	tab := make([]byte, 2*methodEntrySize)
	binary.LittleEndian.PutUint64(tab[methodLenOff:], 4)
	binary.LittleEndian.PutUint64(tab[methodEntrySize+methodLenOff:], 9)
	for i := range 4 {
		tab[methodEntrySize+methodFnOff+i] = 0xaa // a placeholder the cut clears
	}
	segs := [][]byte{[]byte("Area"), []byte("pkg.perim"), tab, make([]byte, itabFunsOff+8), make([]byte, 8), make([]byte, 16)}
	if facts != nil {
		segs = append(segs, []byte(*facts))
	}
	var data []byte
	data = appendUleb(data, uint64(len(segs)))
	var starts []int
	for _, s := range segs {
		data = append(data, 0, 0x41, 0, 0x0b)
		data = appendUleb(data, uint64(len(s)))
		starts = append(starts, len(data))
		data = append(data, s...)
	}
	var st []byte
	nsym := 9
	if facts != nil {
		nsym++
	}
	st = appendUleb(st, uint64(nsym))
	st = append(st, 0, symUndefined, 0) // 0: pkg.T.Area
	st = append(st, 0, symUndefined, 1) // 1: pkg.T.perim
	dsym := func(name string, seg int) {
		st = append(st, symData, 0)
		st = appendName(st, name)
		st = appendUleb(st, uint64(seg))
		st = appendUleb(st, 0)
		st = appendUleb(st, uint64(len(segs[seg])))
	}
	dsym("go:str.a", 0)                    // 2
	dsym("go:str.p", 1)                    // 3
	dsym("type:pkg.T.methods", 2)          // 4
	dsym("itab:pkg.T,pkg.I", 3)            // 5
	st = append(st, symData, symUndefined) // 6: the signature descriptor
	st = appendName(st, "type:func() int")
	dsym("type:pkg.T.tfns", 4)   // 7
	dsym("type:pkg.T.mexprs", 5) // 8
	if facts != nil {
		dsym(factsName, 6) // 9
	}
	var link []byte
	link = appendName(link, "linking")
	link = appendUleb(link, linkingVersion)
	link = append(link, subSymbolTable)
	link = appendUleb(link, uint64(len(st)))
	link = append(link, st...)
	type rl struct {
		typ      byte
		off, sym int
	}
	m, it, tf, mx := starts[2], starts[3], starts[4], starts[5]
	var rs []rl
	for k, nameSym := range []int{2, 3} {
		e := m + k*methodEntrySize
		rs = append(rs, rl{relocMemoryAddrI32, e + methodNameOff, nameSym}, rl{relocMemoryAddrI32, e + methodTypOff, 6}, rl{relocTableIndexI32, e + methodFnOff, k})
		rs = append(rs, rl{relocTableIndexI32, it + itabFunsOff + 4*k, k}, rl{relocTableIndexI32, tf + 4*k, k})
		rs = append(rs, rl{relocMemoryAddrI32, mx + 8*k, 6}, rl{relocMemoryAddrI32, mx + 8*k + 4, nameSym})
	}
	var rel []byte
	rel = appendName(rel, "reloc.DATA")
	rel = appendUleb(rel, 1) // the data section's index
	rel = appendUleb(rel, uint64(len(rs)))
	for _, r := range rs {
		rel = append(rel, r.typ)
		rel = appendUleb(rel, uint64(r.off))
		rel = appendUleb(rel, uint64(r.sym))
		if relocHasAddend(r.typ) {
			rel = appendSleb(rel, 0)
		}
	}
	return Encode([]Section{{secImport, imp}, {secData, data}, {SecCustom, link}, {SecCustom, rel}})
}

// relocsOf lists the relocations of the object as "symbol@table+offset".
func relocsOf(t *testing.T, b []byte) []string {
	t.Helper()
	o, err := parsePruneObj(b)
	if err != nil || o == nil {
		t.Fatalf("parse: %v", err)
	}
	var out []string
	for _, r := range o.relocs {
		for _, s := range o.syms {
			if s.kind == symData && s.defined && r.off >= o.symStart(s) && r.off < o.symStart(s)+s.size {
				name := strings.TrimPrefix(s.name, "type:pkg.T.")
				out = append(out, o.syms[r.sym].name+"@"+name+"+"+itoa(r.off-o.symStart(s)))
			}
		}
	}
	slices.Sort(out)
	return out
}

func itoa(n int) string { return fmt.Sprintf("%02d", n) }

// TestPruneMethods: the entries of a method no object calls through an
// interface lose their relocations in the method table, tfns, mexprs and
// the itab, and read 0; a called method keeps all of them. A facts symbol
// renamed by a module merge still counts. Without facts, or with a bad
// header, nothing changes.
func TestPruneMethods(t *testing.T) {
	facts := pruneFactsHeader + "\nArea\ttype:func() int\nrc\n"
	for _, name := range []string{PruneFactsSymbol, PruneFactsSymbol + ".1"} {
		obj := pruneTestObj(name, &facts)
		out, st, err := PruneMethods([][]byte{obj}, nil)
		if err != nil || st.Skip != "" {
			t.Fatalf("%s: PruneMethods: %v, skip %q", name, err, st.Skip)
		}
		if st.Entries != 5 || st.DeadFuncs != 1 {
			t.Errorf("%s: stats %+v, want 5 entries and 1 dead function", name, st)
		}
		before, after := relocsOf(t, obj), relocsOf(t, out[0])
		var gone []string
		for _, r := range before {
			if !slices.Contains(after, r) {
				gone = append(gone, r)
			}
		}
		want := []string{"go:str.p@mexprs+12", "pkg.T.perim@itab:pkg.T,pkg.I+20", "pkg.T.perim@methods+44", "pkg.T.perim@tfns+04", "type:func() int@mexprs+08"}
		if !slices.Equal(gone, want) {
			t.Errorf("%s: relocations cut:\n%v\nwant\n%v", name, gone, want)
		}
		o, _ := parsePruneObj(out[0])
		e := o.symStart(o.byName["type:pkg.T.methods"]) + methodEntrySize + methodFnOff
		if d := o.ss[o.dataSec].Data[e : e+4]; !bytes.Equal(d, []byte{0, 0, 0, 0}) {
			t.Errorf("%s: the cut entry reads % x, want 0", name, d)
		}
	}

	// ke keeps exported methods only: perim stays cut.
	ke := pruneFactsHeader + "\nke\n"
	if _, st, _ := PruneMethods([][]byte{pruneTestObj(PruneFactsSymbol, &ke)}, nil); st.DeadFuncs != 1 {
		t.Errorf("ke: %d dead functions, want 1 (perim)", st.DeadFuncs)
	}
	for name, f := range map[string]*string{"no facts": nil, "bad header": ptr("x\n")} {
		obj := pruneTestObj(PruneFactsSymbol, f)
		out, st, err := PruneMethods([][]byte{obj}, nil)
		if err != nil || st.Skip == "" || st.Obj != 0 || !bytes.Equal(out[0], obj) {
			t.Errorf("%s: err %v, skip %q (object %d), changed %v; want object 0 unchanged with a reason", name, err, st.Skip, st.Obj, !bytes.Equal(out[0], obj))
		}
	}
}

func ptr(s string) *string { return &s }

// factsObj builds an object that holds only the facts text, as a group
// the backend split off a module keeps it.
func factsObj(facts string) []byte { return namedFactsObj(PruneFactsSymbol+".3", facts) }

// namedFactsObj: facts in a data symbol of the given name, without data
// relocations.
func namedFactsObj(name, facts string) []byte {
	var data []byte
	data = appendUleb(data, 1)
	data = append(data, 0, 0x41, 0, 0x0b)
	data = appendUleb(data, uint64(len(facts)))
	data = append(data, facts...)
	var st []byte
	st = appendUleb(st, 1)
	st = append(st, symData, 0)
	st = appendName(st, name)
	st = appendUleb(st, 0)
	st = appendUleb(st, 0)
	st = appendUleb(st, uint64(len(facts)))
	var link []byte
	link = appendName(link, "linking")
	link = appendUleb(link, linkingVersion)
	link = append(link, subSymbolTable)
	link = appendUleb(link, uint64(len(st)))
	link = append(link, st...)
	return Encode([]Section{{secData, data}, {SecCustom, link}})
}

// TestPruneMethodsSplit: the backend splits a large module into groups,
// and the facts stay in one of them, which may have no data relocations
// (factsObj has none). A group without facts is pruned by the facts of
// its module's other groups. Facts of another module, or of no module, stop
// the pass: that module's calls are unknown.
func TestPruneMethodsSplit(t *testing.T) {
	facts := pruneFactsHeader + "\nArea\ttype:func() int\n"
	tables := pruneTestObj(PruneFactsSymbol, nil)
	objs := [][]byte{tables, factsObj(facts)}
	out, st, err := PruneMethods(objs, []int{0, 0})
	if err != nil || st.Skip != "" || st.DeadFuncs != 1 || bytes.Equal(out[0], tables) {
		t.Errorf("one module: err %v, stats %+v, object 0 changed %v; want perim cut", err, st, !bytes.Equal(out[0], tables))
	}
	for _, c := range []struct {
		name   string
		module []int
		objs   [][]byte
	}{
		{"each object its own module", nil, objs},
		{"facts of another module", []int{0, 1}, objs},
		{"no facts", []int{0, 0}, [][]byte{tables, tables}},
	} {
		out, st, err := PruneMethods(c.objs, c.module)
		if err != nil || st.Skip == "" || st.Obj != 0 || !bytes.Equal(out[0], tables) {
			t.Errorf("%s: err %v, stats %+v; want object 0 unchanged with a reason", c.name, err, st)
		}
	}
	// The split names local constants by their contents: the facts are
	// found by their header.
	renamed := [][]byte{tables, namedFactsObj(".k0123456789abcdef.0.g01234567", facts)}
	if out, st, err := PruneMethods(renamed, []int{0, 0}); err != nil || st.Skip != "" || st.DeadFuncs != 1 || bytes.Equal(out[0], tables) {
		t.Errorf("renamed facts: err %v, stats %+v; want perim cut", err, st)
	}
	if _, _, err := PruneMethods(objs, []int{0}); err == nil {
		t.Errorf("1 module number for 2 objects: no error")
	}
}

func TestSleb(t *testing.T) {
	for _, v := range []int64{0, 1, -1, 63, 64, -64, -65, 1 << 40, -(1 << 40)} {
		r := &rd{b: appendSleb(nil, v)}
		if got := r.sleb(); got != v || r.err != nil || r.i != len(r.b) {
			t.Errorf("sleb round trip %d: got %d, err %v", v, got, r.err)
		}
	}
}
