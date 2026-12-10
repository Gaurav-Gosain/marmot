package wasmfile

import (
	"encoding/binary"
	"testing"
)

// layoutModule is a linked module's data section with the segments .rodata
// at 1024 (40 bytes), .data at 1064 and the record marmot_wasmlayout at 2000
// (the tag, then {1, 0}), and a name section that names them (subsection 9).
func layoutModule(t *testing.T, withNames bool) []byte {
	t.Helper()
	seg := func(addr int64, data []byte) []byte {
		b := []byte{0, 0x41}
		b = appendSleb(b, addr)
		b = append(b, 0x0b)
		b = appendUleb(b, uint64(len(data)))
		return append(b, data...)
	}
	rec := append([]byte(LayoutTag), make([]byte, 8)...)
	binary.LittleEndian.PutUint32(rec[8:], 1)
	data := appendUleb(nil, 3)
	data = append(data, seg(1024, make([]byte, 40))...)
	data = append(data, seg(1064, []byte{1, 2, 3, 4})...)
	data = append(data, seg(2000, rec)...)
	ss := []Section{{secData, data}}
	if withNames {
		var sub []byte
		sub = appendUleb(sub, 3)
		for i, n := range []string{".rodata", ".data", "marmot_wasmlayout"} {
			sub = appendUleb(sub, uint64(i))
			sub = appendUleb(sub, uint64(len(n)))
			sub = append(sub, n...)
		}
		name := appendUleb(nil, 4)
		name = append(name, "name"...)
		name = append(name, 9)
		name = appendUleb(name, uint64(len(sub)))
		name = append(name, sub...)
		ss = append(ss, Section{SecCustom, name})
	}
	return Encode(ss)
}

func TestRodataBounds(t *testing.T) {
	m := layoutModule(t, true)
	ok, err := RodataBounds(m)
	if err != nil || !ok {
		t.Fatalf("RodataBounds: %v, %v", ok, err)
	}
	ss, err := Parse(m)
	if err != nil {
		t.Fatal(err)
	}
	segs, err := activeSegments(ss[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	r := ss[0].Data[segs[2].start:segs[2].end]
	if lo, hi := binary.LittleEndian.Uint32(r[8:]), binary.LittleEndian.Uint32(r[12:]); lo != 1024 || hi != 1064 {
		t.Errorf("record = [%d, %d), want [1024, 1064)", lo, hi)
	}
	lo, hi, found, err := LayoutRecord(m)
	if err != nil || !found || lo != 1024 || hi != 1064 {
		t.Errorf("LayoutRecord = %d, %d, %v, %v; want 1024, 1064", lo, hi, found, err)
	}
}

// Without segment names the module stays as it is, and the runtime scans
// .rodata.
func TestRodataBoundsNoNames(t *testing.T) {
	m := layoutModule(t, false)
	before := string(m)
	ok, err := RodataBounds(m)
	if err != nil || ok || string(m) != before {
		t.Fatalf("RodataBounds without names: %v, %v, changed %v", ok, err, string(m) != before)
	}
	if lo, hi, found, _ := LayoutRecord(m); !found || lo != 1 || hi != 0 {
		t.Errorf("LayoutRecord of the unwritten record = %d, %d, %v; want 1, 0", lo, hi, found)
	}
}

// A final module: wasm-opt drops the trailing zero bytes of a segment, so
// the record, the last data in memory, ends early; or it holds the record in
// a passive segment. LayoutRecord reads both.
func TestLayoutRecordFinal(t *testing.T) {
	rec := append([]byte(LayoutTag), 0, 4, 0, 0, 0x28, 4) // [1024, 1064), zeros dropped
	for _, c := range []struct {
		name string
		seg  []byte
	}{
		{"trimmed", append(append([]byte{0, 0x41}, appendSleb(nil, 2000)...), 0x0b)},
		{"passive", []byte{1}},
	} {
		data := appendUleb(nil, 2)
		data = append(data, 0, 0x41)
		data = appendSleb(data, 1024)
		data = append(data, 0x0b)
		data = appendUleb(data, 40)
		data = append(data, make([]byte, 40)...)
		data = append(data, c.seg...)
		data = appendUleb(data, uint64(len(rec)))
		data = append(data, rec...)
		lo, hi, found, err := LayoutRecord(Encode([]Section{{secData, data}}))
		if err != nil || !found || lo != 1024 || hi != 1064 {
			t.Errorf("%s: LayoutRecord = %d, %d, %v, %v; want 1024, 1064", c.name, lo, hi, found, err)
		}
	}
}
