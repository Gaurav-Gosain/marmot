package wasmfile

import (
	"errors"
	"fmt"
	"math"
)

// TypeLinkSegment is the data segment of the type link table: a list of
// type descriptor addresses that reflect searches (rt_typelinks reads it
// through the linker's __start_ and __stop_ symbols).
const TypeLinkSegment = "marmot_tlinks"

// Relocatable object constants (WebAssembly tool conventions, Linking.md).
const (
	secImport = 2
	secData   = 11

	linkingVersion = 2
	subSegmentInfo = 5
	subSymbolTable = 8

	symData         = 1
	symBindingLocal = 0x2
	symHidden       = 0x4
	symUndefined    = 0x10

	segRetain = 0x4

	relocMemoryAddrI32 = 5
)

// TypeLinkObject returns a wasm32 relocatable object with one retained data
// segment named TypeLinkSegment that holds the address of each symbol in
// syms, 4 bytes each, in order. The symbols are undefined data symbols: the
// link resolves them to the descriptors. The linker keeps the segment, and
// the segment keeps only descriptors that are in syms.
func TypeLinkObject(syms []string) []byte {
	// Import section: the linear memory, as compilers write it.
	var imp []byte
	imp = appendUleb(imp, 1)
	imp = appendName(imp, "env")
	imp = appendName(imp, "__linear_memory")
	imp = append(imp, 2, 0, 0) // memory, limits: no maximum, minimum 0

	// Data section: one active segment at offset 0 of the object's data.
	size := uint64(4 * len(syms))
	var data []byte
	data = appendUleb(data, 1)
	data = append(data, 0, 0x41, 0, 0x0b) // memory 0, i32.const 0, end
	data = appendUleb(data, size)
	first := len(data) // the offset of the first address in the section
	data = append(data, make([]byte, size)...)

	// linking: the segment's name, alignment and flags, then the symbols:
	// 0 is the table itself, 1.. the descriptors.
	var seg []byte
	seg = appendUleb(seg, 1)
	seg = appendName(seg, TypeLinkSegment)
	seg = appendUleb(seg, 2) // alignment 1<<2
	seg = appendUleb(seg, segRetain)
	var tab []byte
	tab = appendUleb(tab, uint64(len(syms)+1))
	tab = append(tab, symData)
	tab = appendUleb(tab, symBindingLocal|symHidden)
	tab = appendName(tab, "marmot.tlinks")
	tab = appendUleb(tab, 0) // segment
	tab = appendUleb(tab, 0) // offset
	tab = appendUleb(tab, size)
	for _, s := range syms {
		tab = append(tab, symData)
		tab = appendUleb(tab, symUndefined|symHidden)
		tab = appendName(tab, s)
	}
	var link []byte
	link = appendName(link, "linking")
	link = appendUleb(link, linkingVersion)
	link = append(link, subSegmentInfo)
	link = appendUleb(link, uint64(len(seg)))
	link = append(link, seg...)
	link = append(link, subSymbolTable)
	link = appendUleb(link, uint64(len(tab)))
	link = append(link, tab...)

	// reloc.DATA: each address is a memory address relocation against its
	// symbol. The target is section 1, the data section.
	var rel []byte
	rel = appendName(rel, "reloc.DATA")
	rel = appendUleb(rel, 1)
	rel = appendUleb(rel, uint64(len(syms)))
	for i := range syms {
		rel = append(rel, relocMemoryAddrI32)
		rel = appendUleb(rel, uint64(first+4*i))
		rel = appendUleb(rel, uint64(i+1))
		rel = append(rel, 0) // addend 0 (signed LEB)
	}
	return Encode([]Section{{secImport, imp}, {secData, data}, {SecCustom, link}, {SecCustom, rel}})
}

// TypeLinkTargets returns the symbols that the TypeLinkSegment segment of
// the relocatable object obj points to: the type link entries that codegen
// wrote. An object without the segment has none.
func TypeLinkTargets(obj []byte) ([]string, error) {
	ss, err := Parse(obj)
	if err != nil {
		return nil, err
	}
	dataSec := -1
	var segs [][2]int // [start, end) of each data segment in the data section
	var segNames []string
	var syms []string // symbol names by index ("" when unnamed)
	var rel []byte
	for i, s := range ss {
		switch {
		case s.ID == secData:
			dataSec = i
			if segs, err = dataSegments(s.Data); err != nil {
				return nil, fmt.Errorf("data section: %v", err)
			}
		case s.Name() == "linking":
			if segNames, syms, err = linking(s.Data); err != nil {
				return nil, fmt.Errorf("linking section: %v", err)
			}
		case s.Name() == "reloc.DATA":
			rel = s.Data
		}
	}
	tab := -1
	for i, n := range segNames {
		if n == TypeLinkSegment {
			tab = i
		}
	}
	if tab < 0 || rel == nil {
		return nil, nil
	}
	if dataSec < 0 || tab >= len(segs) {
		return nil, errors.New("the type link segment has no data")
	}
	r := &rd{b: rel}
	r.name()
	if r.u() != uint64(dataSec) {
		return nil, errors.New("reloc.DATA is not for the data section")
	}
	var out []string
	for n := r.u(); n > 0 && r.err == nil; n-- {
		typ, off, sym := r.byte(), r.index(), r.index()
		switch typ {
		case 3, 4, 5, 8, 9, 11, 14, 15, 16, 17, 21, 22, 23, 25: // with an addend
			r.s()
		case 0, 1, 2, 6, 7, 10, 12, 13, 18, 19, 20, 24, 26:
		default:
			return nil, fmt.Errorf("relocation type %d", typ)
		}
		if off >= segs[tab][0] && off < segs[tab][1] {
			if typ != relocMemoryAddrI32 && typ != 16 || sym >= len(syms) {
				return nil, fmt.Errorf("type link relocation %d against symbol %d", typ, sym)
			}
			out = append(out, syms[sym])
		}
	}
	return out, r.err
}

// dataSegments returns where each segment's bytes are in a data section.
func dataSegments(b []byte) ([][2]int, error) {
	r := &rd{b: b}
	var segs [][2]int
	for n := r.u(); n > 0 && r.err == nil; n-- {
		flags := r.u()
		if flags == 2 {
			r.u() // memory index
		}
		if flags != 1 { // an active segment: a constant offset expression
			if op := r.byte(); op != 0x41 && op != 0x42 {
				return nil, fmt.Errorf("offset expression opcode %#x", op)
			}
			r.s()
			if r.byte() != 0x0b {
				return nil, errors.New("offset expression without end")
			}
		}
		data := r.payload()
		if r.err != nil {
			return nil, r.err
		}
		segs = append(segs, [2]int{r.i - len(data), r.i})
	}
	return segs, r.err
}

// linking returns the segment names and the symbol names of a linking
// section.
func linking(b []byte) (segs, syms []string, err error) {
	r := &rd{b: b}
	r.name()
	if v := r.u(); v != linkingVersion {
		return nil, nil, fmt.Errorf("version %d", v)
	}
	for r.i < len(r.b) && r.err == nil {
		kind := r.byte()
		body := rd{b: r.payload()}
		switch kind {
		case subSegmentInfo:
			for c := body.u(); c > 0 && body.err == nil; c-- {
				segs = append(segs, body.name())
				body.u() // alignment
				body.u() // flags
			}
		case subSymbolTable:
			for c := body.u(); c > 0 && body.err == nil; c-- {
				k, flags := body.byte(), body.u()
				name := ""
				switch k {
				case 0, 2, 4, 5: // function, global, tag, table
					body.u()
					if flags&symUndefined == 0 || flags&0x40 != 0 { // defined, or an explicit name
						name = body.name()
					}
				case symData:
					name = body.name()
					if flags&symUndefined == 0 {
						body.u() // segment
						body.u() // offset
						body.u() // size
					}
				case 3: // section
					body.u()
				default:
					return nil, nil, fmt.Errorf("symbol kind %d", k)
				}
				syms = append(syms, name)
			}
		}
		if body.err != nil {
			return nil, nil, body.err
		}
	}
	return segs, syms, r.err
}

// rd reads LEB128 numbers, bytes and names; the first error stops it.
type rd struct {
	b   []byte
	i   int
	err error
}

func (r *rd) byte() byte {
	if r.err != nil || r.i >= len(r.b) {
		r.fail()
		return 0
	}
	r.i++
	return r.b[r.i-1]
}

func (r *rd) u() uint64 {
	if r.err != nil {
		return 0
	}
	v, k, err := uleb(r.b[min(r.i, len(r.b)):])
	if err != nil {
		r.fail()
		return 0
	}
	r.i += k
	return v
}

// s skips a signed LEB128 number.
func (r *rd) s() {
	for r.err == nil {
		if r.byte()&0x80 == 0 {
			return
		}
	}
}

// payload reads a length-prefixed byte string. Check the unsigned length
// against the bytes left before converting it or advancing the cursor.
func (r *rd) payload() []byte {
	n := r.u()
	if r.err != nil || n > uint64(len(r.b)-r.i) {
		r.fail()
		return nil
	}
	start := r.i
	r.i += int(n)
	return r.b[start:r.i]
}

func (r *rd) name() string { return string(r.payload()) }

// index reads a wasm32 index or offset used as a Go slice index.
func (r *rd) index() int {
	v := r.u()
	if v > math.MaxUint32 || v > math.MaxInt {
		r.fail()
		return 0
	}
	return int(v)
}

func (r *rd) fail() {
	if r.err == nil {
		r.err = errors.New("cut short or bad LEB128")
	}
	r.i = len(r.b)
}
