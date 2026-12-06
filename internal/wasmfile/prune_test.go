package wasmfile

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

// pruneTestObj builds a relocatable object with a method table of two
// entries (Area, called through an interface per the facts; perim, not),
// an itab with both, and the facts text (nil: no facts symbol).
func pruneTestObj(facts *string) []byte {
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
	for i := range tab[methodFnOff : methodFnOff+4] {
		tab[methodFnOff+i] = 0xaa // the compiler's placeholder, cleared when cut
	}
	segs := [][]byte{[]byte("Area"), []byte("pkg.perim"), tab, make([]byte, itabFunsOff+8)}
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
	nsym := 7
	if facts != nil {
		nsym++
	}
	st = appendUleb(st, uint64(nsym))
	st = append(st, 0, symUndefined, 0) // 0: pkg.T.Area
	st = append(st, 0, symUndefined, 1) // 1: pkg.T.perim
	dsym := func(name string, seg, size int) {
		st = append(st, symData, 0)
		st = appendName(st, name)
		st = appendUleb(st, uint64(seg))
		st = appendUleb(st, 0)
		st = appendUleb(st, uint64(size))
	}
	dsym("go:str.a", 0, 4)                  // 2
	dsym("go:str.p", 1, 9)                  // 3
	dsym("type:pkg.T.methods", 2, len(tab)) // 4
	dsym("itab:pkg.T,pkg.I", 3, itabFunsOff+8)
	st = append(st, symData, symUndefined) // 6: the signature descriptor
	st = appendName(st, "type:func() int")
	if facts != nil {
		dsym(PruneFactsSymbol, 4, len(*facts)) // 7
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
	t0, i0 := starts[2], starts[3]
	rs := []rl{
		{relocMemoryAddrI32, t0 + methodNameOff, 2}, {relocMemoryAddrI32, t0 + methodTypOff, 6}, {relocTableIndexI32, t0 + methodFnOff, 0},
		{relocMemoryAddrI32, t0 + methodEntrySize + methodNameOff, 3}, {relocMemoryAddrI32, t0 + methodEntrySize + methodTypOff, 6}, {relocTableIndexI32, t0 + methodEntrySize + methodFnOff, 1},
		{relocTableIndexI32, i0 + itabFunsOff, 0}, {relocTableIndexI32, i0 + itabFunsOff + 4, 1},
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

// relocTargets lists the function symbols that the object's TABLE_INDEX
// relocations name, in order.
func relocTargets(t *testing.T, b []byte) []string {
	t.Helper()
	o, err := parsePruneObj(b)
	if err != nil || o == nil {
		t.Fatalf("parse: %v", err)
	}
	var out []string
	for _, r := range o.relocs {
		if r.typ == relocTableIndexI32 {
			out = append(out, o.syms[r.sym].name)
		}
	}
	return out
}

// TestPruneMethods: the entries of a method no object calls through an
// interface lose their function relocation (table and itab) and read 0;
// a called method keeps both. Without facts, or with an rc fact, nothing
// changes.
func TestPruneMethods(t *testing.T) {
	facts := pruneFactsHeader + "\nArea\ttype:func() int\n"
	obj := pruneTestObj(&facts)
	out, st, err := PruneMethods([][]byte{obj})
	if err != nil || st.Skip != "" {
		t.Fatalf("PruneMethods: %v, skip %q", err, st.Skip)
	}
	if st.Entries != 2 || st.DeadFuncs != 1 {
		t.Errorf("stats %+v, want 2 entries and 1 dead function", st)
	}
	if got := strings.Join(relocTargets(t, out[0]), ","); got != "pkg.T.Area,pkg.T.Area" {
		t.Errorf("table relocations after the cut: %s, want pkg.T.Area twice", got)
	}
	o, _ := parsePruneObj(out[0])
	d := o.ss[o.dataSec].Data
	for _, s := range o.syms {
		if s.name == "type:pkg.T.methods" {
			e := o.symStart(s) + methodEntrySize + methodFnOff
			if !bytes.Equal(d[e:e+4], []byte{0, 0, 0, 0}) {
				t.Errorf("the cut entry reads % x, want 0", d[e:e+4])
			}
		}
	}
	if len(out[0]) != len(obj)-2*3 {
		t.Errorf("object is %d bytes, want %d (two 3-byte relocations fewer)", len(out[0]), len(obj)-6)
	}

	// ke keeps exported methods only: perim stays cut.
	ke := pruneFactsHeader + "\nke\n"
	if _, st, _ := PruneMethods([][]byte{pruneTestObj(&ke)}); st.DeadFuncs != 1 {
		t.Errorf("ke: %d dead functions, want 1 (perim)", st.DeadFuncs)
	}
	for name, f := range map[string]*string{"no facts": nil, "rc": ptr(pruneFactsHeader + "\nrc\n"), "bad header": ptr("x\n")} {
		obj := pruneTestObj(f)
		out, st, err := PruneMethods([][]byte{obj})
		if err != nil || st.Skip == "" || !bytes.Equal(out[0], obj) {
			t.Errorf("%s: err %v, skip %q, changed %v; want the object unchanged with a reason", name, err, st.Skip, !bytes.Equal(out[0], obj))
		}
	}
}

func ptr(s string) *string { return &s }

func TestSleb(t *testing.T) {
	for _, v := range []int64{0, 1, -1, 63, 64, -64, -65, 1 << 40, -(1 << 40)} {
		r := &rd{b: appendSleb(nil, v)}
		if got := r.sleb(); got != v || r.err != nil || r.i != len(r.b) {
			t.Errorf("sleb round trip %d: got %d, err %v", v, got, r.err)
		}
	}
}
