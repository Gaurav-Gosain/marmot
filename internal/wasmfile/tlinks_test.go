package wasmfile

import (
	"encoding/binary"
	"slices"
	"testing"
)

// TestTypeLinkTargets reads the entries back from an object with the
// segment (the one TypeLinkObject writes) and finds none in an object
// without it.
func TestTypeLinkTargets(t *testing.T) {
	syms := []string{"type:[]main.fields", "type:map[string]int", "type:*main.T"}
	got, err := TypeLinkTargets(TypeLinkObject(syms))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, syms) {
		t.Errorf("TypeLinkTargets = %q, want %q", got, syms)
	}
	if got, err := TypeLinkTargets(Encode(nil)); err != nil || got != nil {
		t.Errorf("an empty object: %q, %v", got, err)
	}
	if _, err := TypeLinkTargets(TypeLinkObject(syms)[:60]); err == nil {
		t.Error("a cut object read without an error")
	}
}

// TestTypeLinkObject reads the object back: its sections, the segment's
// name and flags, the symbols, and one relocation per address at the right
// offset of the data section.
func TestTypeLinkObject(t *testing.T) {
	syms := []string{"type:[]int", "type:map[string]int", "type:*main.T"}
	ss, err := Parse(TypeLinkObject(syms))
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) != 4 || ss[0].ID != secImport || ss[1].ID != secData || ss[2].Name() != "linking" || ss[3].Name() != "reloc.DATA" {
		t.Fatalf("sections: %v", ss)
	}
	r := reader{b: ss[1].Data}
	if r.u() != 1 || r.byte() != 0 || r.byte() != 0x41 || r.byte() != 0 || r.byte() != 0x0b || r.u() != 12 {
		t.Fatalf("data segment header: % x", ss[1].Data)
	}
	first := r.i
	if len(ss[1].Data) != first+12 {
		t.Fatalf("data size %d, want %d", len(ss[1].Data), first+12)
	}
	r = reader{b: ss[2].Data}
	r.name() // "linking"
	if v := r.u(); v != linkingVersion {
		t.Fatalf("linking version %d", v)
	}
	var gotSyms []string
	for r.i < len(r.b) {
		kind, n := r.byte(), int(r.u())
		sub := reader{b: r.b[r.i : r.i+n]}
		r.i += n
		switch kind {
		case subSegmentInfo:
			if sub.u() != 1 || sub.name() != TypeLinkSegment || sub.u() != 2 || sub.u() != segRetain {
				t.Fatalf("segment info: % x", sub.b)
			}
		case subSymbolTable:
			if c := sub.u(); c != uint64(len(syms)+1) {
				t.Fatalf("%d symbols", c)
			}
			if sub.byte() != symData || sub.u() != symBindingLocal|symHidden || sub.name() != "marmot.tlinks" || sub.u() != 0 || sub.u() != 0 || sub.u() != 12 {
				t.Fatalf("table symbol: % x", sub.b)
			}
			for range syms {
				if sub.byte() != symData || sub.u() != symUndefined|symHidden {
					t.Fatalf("descriptor symbol: % x", sub.b)
				}
				gotSyms = append(gotSyms, sub.name())
			}
		}
	}
	if len(gotSyms) != len(syms) {
		t.Fatalf("symbols %q, want %q", gotSyms, syms)
	}
	for i := range syms {
		if gotSyms[i] != syms[i] {
			t.Errorf("symbol %d: %q, want %q", i+1, gotSyms[i], syms[i])
		}
	}
	r = reader{b: ss[3].Data}
	r.name()
	if r.u() != 1 || r.u() != uint64(len(syms)) {
		t.Fatalf("reloc header: % x", ss[3].Data)
	}
	for i := range syms {
		if r.byte() != relocMemoryAddrI32 || r.u() != uint64(first+4*i) || r.u() != uint64(i+1) || r.byte() != 0 {
			t.Fatalf("relocation %d: % x", i, ss[3].Data)
		}
	}
	if binary.LittleEndian.Uint32(ss[1].Data[first:]) != 0 {
		t.Error("addresses are not zero before the link")
	}
}

type reader struct {
	b []byte
	i int
}

func (r *reader) byte() byte { c := r.b[r.i]; r.i++; return c }

func (r *reader) u() uint64 {
	v, k, err := uleb(r.b[r.i:])
	if err != nil {
		panic(err)
	}
	r.i += k
	return v
}

func (r *reader) name() string {
	n := int(r.u())
	s := string(r.b[r.i : r.i+n])
	r.i += n
	return s
}
