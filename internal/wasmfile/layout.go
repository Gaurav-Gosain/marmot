package wasmfile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
)

// RodataBounds writes the bounds of the .rodata data segment of a linked
// module into the runtime's record, the data segment marmot_wasmlayout
// (os_wasi.c rt_wasmlayout): the tag LayoutTag, then two little-endian
// 32-bit words, start and end. wasm-ld
// defines no symbol for the end of .rodata, and the runtime does not scan
// it: constant data holds no heap address, and in a low heap its bytes
// (string tails, small integers) read as heap addresses. Both segments are
// found by their names in the name section, so the module must still have
// it. It reports whether it wrote the record: a module without either
// segment is left as it is, and the runtime then scans .rodata.
func RodataBounds(b []byte) (bool, error) {
	ss, err := Parse(b)
	if err != nil {
		return false, err
	}
	var data []byte
	names := map[uint64]string{}
	for _, s := range ss {
		switch {
		case s.ID == secData:
			data = s.Data
		case s.Name() == "name":
			if err := dataSegmentNames(s.Data, names); err != nil {
				return false, err
			}
		}
	}
	if data == nil {
		return false, nil
	}
	segs, err := activeSegments(data)
	if err != nil {
		return false, err
	}
	ro, rec := -1, -1
	for i := range segs {
		switch names[uint64(i)] {
		case ".rodata":
			ro = i
		case "marmot_wasmlayout":
			rec = i
		}
	}
	if ro < 0 || rec < 0 {
		return false, nil
	}
	r, l := segs[ro], segs[rec]
	if r.addr < 0 || l.addr < 0 || l.end-l.start < 16 || string(data[l.start:l.start+8]) != LayoutTag {
		return false, errors.New("marmot_wasmlayout: not an active segment of 16 bytes with its tag")
	}
	// data aliases b: the record is written in place.
	binary.LittleEndian.PutUint32(data[l.start+8:], uint32(r.addr))
	binary.LittleEndian.PutUint32(data[l.start+12:], uint32(r.addr+int64(r.end-r.start)))
	return true, nil
}

// LayoutTag starts the runtime's layout record.
const LayoutTag = "marmotRO"

// LayoutRecord returns the .rodata bounds in a module's layout record. It
// finds the record by its tag in the memory image of the active data
// segments, so it also reads a final module, whose segments wasm-opt may
// have split, merged and renamed. Memory past the last segment reads as
// zeros, as in a running module: wasm-opt drops a segment's trailing zero
// bytes, so the record's last segment can end inside the record. A record in
// a passive segment is read from that segment alone. found is false when no
// segment holds the tag.
func LayoutRecord(b []byte) (start, end uint32, found bool, err error) {
	ss, err := Parse(b)
	if err != nil {
		return 0, 0, false, err
	}
	for _, s := range ss {
		if s.ID != secData {
			continue
		}
		segs, err := activeSegments(s.Data)
		if err != nil {
			return 0, 0, false, err
		}
		lo, hi := int64(-1), int64(0)
		for _, sg := range segs {
			if sg.addr < 0 {
				continue
			}
			if lo < 0 || sg.addr < lo {
				lo = sg.addr
			}
			hi = max(hi, sg.addr+int64(sg.end-sg.start))
		}
		if lo >= 0 && hi-lo <= 1<<30 {
			mem := make([]byte, hi-lo+16) // zeros past the last segment
			for _, sg := range segs {
				if sg.addr >= 0 {
					copy(mem[sg.addr-lo:], s.Data[sg.start:sg.end])
				}
			}
			if i := bytes.Index(mem[:hi-lo], []byte(LayoutTag)); i >= 0 {
				return binary.LittleEndian.Uint32(mem[i+8:]), binary.LittleEndian.Uint32(mem[i+12:]), true, nil
			}
		}
		for _, sg := range segs {
			if sg.addr >= 0 {
				continue
			}
			seg := append(append([]byte(nil), s.Data[sg.start:sg.end]...), make([]byte, 16)...)
			if i := bytes.Index(seg[:sg.end-sg.start], []byte(LayoutTag)); i >= 0 {
				return binary.LittleEndian.Uint32(seg[i+8:]), binary.LittleEndian.Uint32(seg[i+12:]), true, nil
			}
		}
		return 0, 0, false, nil
	}
	return 0, 0, false, nil
}

// segment: where a data segment's bytes are in the data section, and its
// address (-1 for a passive segment).
type segment struct {
	start, end int
	addr       int64
}

func activeSegments(b []byte) ([]segment, error) {
	r := &rd{b: b}
	var segs []segment
	for n := r.u(); n > 0 && r.err == nil; n-- {
		flags := r.u()
		if flags == 2 {
			r.u() // memory index
		}
		addr := int64(-1)
		if flags != 1 {
			if op := r.byte(); op != 0x41 {
				return nil, errors.New("data segment offset is not i32.const")
			}
			addr = r.sleb()
			if addr < math.MinInt32 || addr > math.MaxInt32 {
				return nil, errors.New("data segment offset exceeds i32")
			}
			if r.byte() != 0x0b {
				return nil, errors.New("offset expression without end")
			}
		}
		data := r.payload()
		if r.err != nil {
			return nil, errors.New("data section cut short")
		}
		segs = append(segs, segment{r.i - len(data), r.i, addr})
	}
	return segs, r.err
}

// dataSegmentNames reads the data segment names (subsection 9) of a name
// section into names.
func dataSegmentNames(b []byte, names map[uint64]string) error {
	r := &rd{b: b}
	r.name() // "name"
	for r.i < len(r.b) && r.err == nil {
		id := r.byte()
		body := rd{b: r.payload()}
		if id == nameData {
			for k := body.u(); k > 0 && body.err == nil; k-- {
				idx := body.u()
				names[idx] = body.name()
			}
			if body.err != nil {
				return body.err
			}
		}
	}
	return r.err
}
