package main

import (
	"bytes"
	"errors"
	"fmt"
)

// The parts of a wasm module rtroots reads: custom sections by name and
// the value of each exported i32 global (wasm-ld exports a data symbol as
// a global holding its address).
type wasmMod struct {
	custom  map[string][]byte
	exports map[string]uint64
	segs    []segment // active data segments, by index
}

// A data segment of a linked module: its bytes in memory and its name (from
// the name section; wasm-ld names them after the sections they hold).
type segment struct {
	name string
	bounds
}

type rd struct {
	b   []byte
	err error
}

func (r *rd) byte() byte {
	if len(r.b) == 0 {
		r.err = errors.New("truncated module")
		return 0
	}
	c := r.b[0]
	r.b = r.b[1:]
	return c
}

func (r *rd) uleb() uint64 {
	var v uint64
	for s := uint(0); ; s += 7 {
		c := r.byte()
		v |= uint64(c&0x7f) << s
		if c&0x80 == 0 || r.err != nil {
			return v
		}
	}
}

func (r *rd) sleb() int64 {
	var v int64
	var s uint
	for {
		c := r.byte()
		v |= int64(c&0x7f) << s
		s += 7
		if c&0x80 == 0 || r.err != nil {
			if s < 64 && c&0x40 != 0 {
				v |= -1 << s
			}
			return v
		}
	}
}

func (r *rd) bytes(n uint64) []byte {
	if uint64(len(r.b)) < n {
		r.err = errors.New("truncated module")
		return nil
	}
	p := r.b[:n]
	r.b = r.b[n:]
	return p
}

func (r *rd) name() string { return string(r.bytes(r.uleb())) }

func parseWasm(b []byte) (*wasmMod, error) {
	if len(b) < 8 || !bytes.Equal(b[:4], []byte("\x00asm")) {
		return nil, errors.New("not a wasm module")
	}
	w := &wasmMod{custom: map[string][]byte{}, exports: map[string]uint64{}}
	r := &rd{b: b[8:]}
	nimpglobals := 0
	var globals []uint64 // defined globals: the i32.const of each, else 0
	type exp struct {
		name string
		idx  uint64
	}
	var exps []exp
	for len(r.b) > 0 && r.err == nil {
		id := r.byte()
		s := &rd{b: r.bytes(r.uleb())}
		switch id {
		case 0:
			n := s.name()
			w.custom[n] = s.b
		case 2: // imports
			for i, n := uint64(0), s.uleb(); i < n && s.err == nil; i++ {
				s.name()
				s.name()
				switch s.byte() {
				case 0:
					s.uleb()
				case 1:
					s.byte()
					if s.byte()&1 != 0 {
						s.uleb()
						s.uleb()
					} else {
						s.uleb()
					}
				case 2:
					f := s.byte()
					s.uleb()
					if f&1 != 0 {
						s.uleb()
					}
				case 3:
					s.byte()
					s.byte()
					nimpglobals++
				default:
					return nil, errors.New("unknown import kind")
				}
			}
		case 6: // globals
			for i, n := uint64(0), s.uleb(); i < n && s.err == nil; i++ {
				s.byte() // type
				s.byte() // mutability
				var v uint64
				if op := s.byte(); op == 0x41 {
					v = uint64(uint32(s.sleb()))
				} else {
					for op != 0x0b && s.err == nil { // another constant expression
						op = s.byte()
					}
					globals = append(globals, 0)
					continue
				}
				if s.byte() != 0x0b {
					return nil, errors.New("unexpected global initializer")
				}
				globals = append(globals, v)
			}
		case 11: // data
			for i, n := uint64(0), s.uleb(); i < n && s.err == nil; i++ {
				f := s.uleb()
				var off uint64
				if f == 0 || f == 2 {
					if f == 2 {
						s.uleb()
					}
					if s.byte() != 0x41 {
						return nil, errors.New("a data segment offset that is not i32.const")
					}
					off = uint64(uint32(s.sleb()))
					if s.byte() != 0x0b {
						return nil, errors.New("unexpected data segment offset")
					}
				}
				sz := s.uleb()
				s.bytes(sz)
				w.segs = append(w.segs, segment{bounds: bounds{off, off + sz}})
			}
		case 7: // exports
			for i, n := uint64(0), s.uleb(); i < n && s.err == nil; i++ {
				nm := s.name()
				k := s.byte()
				idx := s.uleb()
				if k == 3 {
					exps = append(exps, exp{nm, idx})
				}
			}
		}
		if s.err != nil {
			return nil, fmt.Errorf("section %d: %v", id, s.err)
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	if err := w.segNames(); err != nil {
		return nil, err
	}
	for _, e := range exps {
		if i := int(e.idx) - nimpglobals; i >= 0 && i < len(globals) {
			w.exports[e.name] = globals[i]
		}
	}
	return w, nil
}

// segNames reads the data segment names (name section, subsection 9).
func (w *wasmMod) segNames() error {
	s := &rd{b: w.custom["name"]}
	for len(s.b) > 0 && s.err == nil {
		id := s.byte()
		sub := &rd{b: s.bytes(s.uleb())}
		if id != 9 {
			continue
		}
		for i, n := uint64(0), sub.uleb(); i < n && sub.err == nil; i++ {
			idx := sub.uleb()
			nm := sub.name()
			if idx < uint64(len(w.segs)) {
				w.segs[idx].name = nm
			}
		}
		if sub.err != nil {
			return sub.err
		}
	}
	return s.err
}

// segOf is the name of the segment that holds address a, or "".
func (w *wasmMod) segOf(a uint64) string {
	for _, s := range w.segs {
		if s.has(a) {
			return s.name
		}
	}
	return ""
}
