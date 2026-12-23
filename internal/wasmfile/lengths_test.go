package wasmfile

import (
	"encoding/binary"
	"math"
	"testing"
)

// Encoded lengths can exceed int, or fit int but wrap when added to
// the current offset. Neither case may panic or move the reader back.
func TestOversizedLengths(t *testing.T) {
	for _, n := range []uint64{1 << 32, math.MaxInt64, 1 << 63, math.MaxUint64} {
		size := appendUleb(nil, n)
		badNames := appendUleb(append(appendName(nil, "name"), 9), n)
		if _, err := NameSubsections(badNames); err == nil {
			t.Errorf("name subsection size %d accepted", n)
		}
		if _, err := Clean(Encode([]Section{{SecCustom, badNames}}), Options{StripDataNames: true}); err == nil {
			t.Errorf("stripped invalid name subsection of size %d", n)
		}
		if _, err := NameSubsections(size); err == nil {
			t.Errorf("custom name length %d accepted", n)
		}
		if got := (Section{SecCustom, size}).Name(); got != "" {
			t.Errorf("custom name length %d gave %q", n, got)
		}
		if _, err := Exports(appendUleb([]byte{1}, n)); err == nil {
			t.Errorf("export name length %d accepted", n)
		}
		if _, err := Frames(Encode([]Section{{SecCode, appendUleb([]byte{1}, n)}})); err == nil {
			t.Errorf("function body size %d accepted", n)
		}
		if _, err := Frames(Encode([]Section{{SecCode, []byte{0}}, {SecCustom, badNames}})); err == nil {
			t.Errorf("frame name subsection size %d accepted", n)
		}
		if err := dataSegmentNames(badNames, map[uint64]string{}); err == nil {
			t.Errorf("segment name subsection size %d accepted", n)
		}
		data := appendUleb([]byte{1, 1}, n) // one passive segment
		if _, err := activeSegments(data); err == nil {
			t.Errorf("layout segment size %d accepted", n)
		}
		if _, err := dataSegments(data); err == nil {
			t.Errorf("object segment size %d accepted", n)
		}
		link := appendUleb(append(appendName(nil, "linking"), linkingVersion, 0), n)
		if _, _, err := linking(link); err == nil {
			t.Errorf("linking subsection size %d accepted", n)
		}
		if _, err := pruneSyms(link, nil); err == nil {
			t.Errorf("pruning subsection size %d accepted", n)
		}
		r := rd{b: size}
		if r.name() != "" || r.err == nil {
			t.Errorf("reader accepted name length %d", n)
		}
	}
}

func TestLengthOverflow(t *testing.T) {
	if _, err := Exports(appendUleb(nil, math.MaxUint64)); err == nil {
		t.Error("oversized export count accepted")
	}
	// The tenth byte has only one usable bit. A larger value used to
	// decode as a zero length, even on a 64-bit host.
	tooWide := appendUleb(nil, 1<<63)
	tooWide[9] = 2
	if _, _, err := uleb(tooWide); err == nil {
		t.Error("accepted a 65-bit length")
	}
	if v, _, err := uleb(appendUleb(nil, math.MaxUint64)); err != nil || v != math.MaxUint64 {
		t.Errorf("maximum uint64: %d, %v", v, err)
	}

	// A name must fit its own subsection even if more bytes follow.
	b := append(appendName(nil, "name"), 9, 3, 1, 0, 1, 0, 0)
	if err := dataSegmentNames(b, map[uint64]string{}); err == nil {
		t.Error("segment name crossed the subsection boundary")
	}
}

func TestPruneLengthOverflow(t *testing.T) {
	facts := pruneFactsHeader + "\nArea\ttype:func() int\n"
	obj := pruneTestObj(PruneFactsSymbol, &facts)
	o, err := parsePruneObj(obj)
	if err != nil {
		t.Fatal(err)
	}
	at := o.symStart(o.byName["type:pkg.T.methods"]) + methodLenOff
	binary.LittleEndian.PutUint64(o.ss[o.dataSec].Data[at:], math.MaxUint64)
	if _, st, err := PruneMethods([][]byte{obj}, nil); err != nil || st.Skip == "" {
		t.Errorf("invalid method name: %+v, %v, want pruning skipped", st, err)
	}
}

func TestObjectRangeOverflow(t *testing.T) {
	// A one-byte segment at MaxInt64 would wrap the end of the image.
	data := appendSleb([]byte{1, 0, 0x41}, math.MaxInt64)
	data = append(data, 0x0b, 1, 0)
	if _, _, _, err := LayoutRecord(Encode([]Section{{secData, data}})); err == nil {
		t.Error("accepted an out-of-range i32.const offset")
	}

	ss, err := Parse(TypeLinkObject([]string{"type:[]int"}))
	if err != nil {
		t.Fatal(err)
	}
	// The type link table begins at byte 6 of data section 1.
	rel := append(appendName(nil, "reloc.DATA"), 1, 1, relocMemoryAddrI32, 6)
	ss[3].Data = append(appendUleb(rel, math.MaxUint64), 0)
	if _, err := TypeLinkTargets(Encode(ss)); err == nil {
		t.Error("accepted an overflowing relocation symbol index")
	}
	ss[3].Data = append(appendUleb(rel[:len(rel)-1], math.MaxInt64), 1, 0)
	if _, err := parsePruneObj(Encode(ss)); err == nil {
		t.Error("accepted an overflowing relocation offset")
	}

	// One defined data symbol in segment zero with an oversized length.
	sym := appendUleb([]byte{1, symData, 0, 1, 'x', 0, 0}, math.MaxInt64)
	link := append(appendName(nil, "linking"), linkingVersion, subSymbolTable)
	ss[2].Data = append(appendUleb(link, uint64(len(sym))), sym...)
	if _, err := parsePruneObj(Encode(ss[:3])); err == nil {
		t.Error("accepted an overflowing data symbol size")
	}
}
