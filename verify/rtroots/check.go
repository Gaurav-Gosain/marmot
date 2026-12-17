package main

import (
	"debug/dwarf"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
)

// A finding: a runtime static with no marker, or with RT_DATA though its
// type holds a pointer or a pointer-sized integer.
type finding struct {
	file, scope, name string
	why               string // "pointer" or "pointer-sized integer"
}

func (f finding) String() string {
	n := f.name
	if f.scope != "" {
		n = f.scope + "." + f.name
	}
	var fix string
	switch f.why {
	case "unmarked (no pointer)", "RT_ROOT or RT_NOTPTR on a static with no pointer":
		fix = "mark it RT_DATA"
	case "pointer", "pointer-sized integer", "unmarked (pointer)", "unmarked (pointer-sized integer)":
		fix = "mark it RT_ROOT (it holds heap pointers) or RT_NOTPTR (it holds none)"
	}
	return fmt.Sprintf("%s: %s: %s: %s", f.file, n, f.why, fix)
}

// isPlainData reports whether a segment is wasm-ld's writable data (.data,
// .bss and their per-symbol forms): a runtime static there has no marker.
func isPlainData(seg string) bool {
	for _, p := range []string{".data", ".bss", ".tdata", ".tbss"} {
		if seg == p || len(seg) > len(p) && seg[:len(p)+1] == p+"." {
			return true
		}
	}
	return false
}

// intTypedefs are the integer typedefs as wide as a pointer, by name.
var intTypedefs = map[string]bool{"uintptr_t": true, "intptr_t": true, "size_t": true, "ssize_t": true, "ptrdiff_t": true}

type bounds struct{ lo, hi uint64 }

var _ = errors.New

func (b bounds) has(a uint64) bool { return a >= b.lo && a < b.hi }

func check(mod []byte) ([]finding, error) {
	w, err := parseWasm(mod)
	if err != nil {
		return nil, err
	}
	dataEnd, ok := w.exports["__data_end"]
	if len(w.segs) == 0 || !ok {
		return nil, errors.New("the module has no data segments or does not export __data_end: link it with --export=__data_end")
	}
	info := w.custom[".debug_info"]
	if info == nil {
		return nil, errors.New("the module has no DWARF (.debug_info): link objects built with -g")
	}
	d, err := dwarf.New(w.custom[".debug_abbrev"], nil, nil, info, w.custom[".debug_line"], nil, w.custom[".debug_ranges"], w.custom[".debug_str"])
	if err != nil {
		return nil, err
	}
	for _, n := range []string{".debug_addr", ".debug_line_str", ".debug_str_offsets", ".debug_rnglists"} {
		if s := w.custom[n]; s != nil {
			if err := d.AddSection(n, s); err != nil {
				return nil, err
			}
		}
	}
	c := &classifier{d: d, memo: map[dwarf.Offset]kind{}}
	var out []finding
	seen := map[uint64]bool{}
	r := d.Reader()
	var file string
	var scopes []string // subprogram names, by depth
	depth := 0
	for {
		e, err := r.Next()
		if err != nil {
			return nil, err
		}
		if e == nil {
			break
		}
		if e.Tag == 0 {
			depth--
			if depth < len(scopes) {
				scopes = scopes[:depth]
			}
			continue
		}
		switch e.Tag {
		case dwarf.TagCompileUnit:
			file, _ = e.Val(dwarf.AttrName).(string)
		case dwarf.TagSubprogram:
			for len(scopes) < depth {
				scopes = append(scopes, "")
			}
			n, _ := e.Val(dwarf.AttrName).(string)
			scopes = append(scopes[:depth], n)
		case dwarf.TagVariable:
			for _, a := range staticAddrs(e) {
				ok := true
				seg := w.segOf(a)
				if seg == "" && a < dataEnd {
					seg = ".bss" // zero data: wasm-ld leaves it out of the module
				}
				marked := seg == "marmot_rtroots" || seg == "marmot_rtnoptr"
				if ok && !seen[a] && (marked || seg == "marmot_rtdata" || isPlainData(seg)) {
					seen[a] = true
					off, _ := e.Val(dwarf.AttrType).(dwarf.Offset)
					k, err := c.kind(off)
					if err != nil {
						return nil, err
					}
					if marked && k != plain {
						continue
					}
					if k != plain || seg != "marmot_rtdata" {
						n, _ := e.Val(dwarf.AttrName).(string)
						sc := ""
						for i := len(scopes) - 1; i >= 0; i-- {
							if scopes[i] != "" {
								sc = scopes[i]
								break
							}
						}
						why := map[kind]string{plain: "no pointer", intptr: "pointer-sized integer", ptr: "pointer"}[k]
						switch {
						case marked:
							why = "RT_ROOT or RT_NOTPTR on a static with no pointer"
						case seg != "marmot_rtdata":
							why = "unmarked (" + why + ")"
						}
						out = append(out, finding{file, sc, n, why})
					}
				}
			}
		}
		if e.Children {
			depth++
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].file != out[j].file {
			return out[i].file < out[j].file
		}
		return out[i].String() < out[j].String()
	})
	return out, nil
}

// staticAddrs are the addresses of a variable's storage: every DW_OP_addr
// of its location, so a global the optimizer split into pieces
// (DW_OP_piece) is checked at each piece. A variable the optimizer folded
// into a constant has no location and no storage.
func staticAddrs(e *dwarf.Entry) []uint64 {
	loc, _ := e.Val(dwarf.AttrLocation).([]byte)
	var out []uint64
	for i := 0; i < len(loc); {
		switch op := loc[i]; op {
		case 0x03: // DW_OP_addr: a 4-byte address on wasm32
			if i+5 > len(loc) {
				return out
			}
			out = append(out, uint64(binary.LittleEndian.Uint32(loc[i+1:])))
			i += 5
		case 0x93, 0x23: // DW_OP_piece, DW_OP_plus_uconst: a ULEB operand
			i++
			for i < len(loc) && loc[i]&0x80 != 0 {
				i++
			}
			i++
		case 0x9f: // DW_OP_stack_value: a value, not storage
			return nil
		default:
			return out
		}
	}
	return out
}

type kind int

const (
	plain  kind = iota
	intptr      // holds a pointer-sized integer typedef, no pointer
	ptr         // holds a data pointer
)

type classifier struct {
	d    *dwarf.Data
	memo map[dwarf.Offset]kind
}

// kind classifies the type at off: ptr when any part of it is a data
// pointer (members, elements, qualifiers and typedefs looked through), else
// intptr when any part is a pointer-sized integer typedef, else plain.
// Function pointers are plain: they are table indices, not heap addresses.
func (c *classifier) kind(off dwarf.Offset) (kind, error) {
	if off == 0 {
		return plain, nil // void
	}
	if k, ok := c.memo[off]; ok {
		return k, nil
	}
	c.memo[off] = plain // a cycle through a struct is not followed twice
	r := c.d.Reader()
	r.Seek(off)
	e, err := r.Next()
	if err != nil {
		return plain, err
	}
	if e == nil {
		return plain, fmt.Errorf("no type entry at %#x", off)
	}
	sub, _ := e.Val(dwarf.AttrType).(dwarf.Offset)
	var k kind
	switch e.Tag {
	case dwarf.TagPointerType, dwarf.TagReferenceType:
		k = ptr
		if sub != 0 {
			r.Seek(sub)
			if t, err := r.Next(); err == nil && t != nil && t.Tag == dwarf.TagSubroutineType {
				k = plain
			}
		}
	case dwarf.TagTypedef:
		n, _ := e.Val(dwarf.AttrName).(string)
		if k, err = c.kind(sub); err != nil {
			return plain, err
		}
		if k == plain && intTypedefs[n] {
			k = intptr
		}
	case dwarf.TagConstType, dwarf.TagVolatileType, dwarf.TagRestrictType, dwarf.TagAtomicType, dwarf.TagArrayType:
		if k, err = c.kind(sub); err != nil {
			return plain, err
		}
	case dwarf.TagStructType, dwarf.TagUnionType, dwarf.TagClassType:
		if !e.Children {
			break
		}
		for {
			m, err := r.Next()
			if err != nil {
				return plain, err
			}
			if m == nil || m.Tag == 0 {
				break
			}
			if m.Children {
				r.SkipChildren()
			}
			if m.Tag != dwarf.TagMember {
				continue
			}
			mt, _ := m.Val(dwarf.AttrType).(dwarf.Offset)
			mk, err := c.kind(mt)
			if err != nil {
				return plain, err
			}
			if mk > k {
				k = mk
			}
		}
	}
	c.memo[off] = k
	return k, nil
}
