package wasmfile

import (
	"errors"
	"fmt"
	"sort"
)

// Frame is the linear-memory stack that one function of a linked module
// takes: the sum of the constant amounts by which it lowers the stack
// pointer global (__stack_pointer). LLVM's wasm code lowers it once in the
// prologue for the static frame and once more for each dynamic alloca
// (marmot's checked frame objects), as
//
//	i32.const N; i32.sub; [up to three more]; global.set SP
//
// or with i32.const -N and i32.add. Every such lowering in the function
// counts, on any path, so the sum bounds the frame from above.
type Frame struct {
	Func    uint32 // function index, imports included
	Name    string // from the name section; "" when it was stripped
	Bytes   int64
	Largest int64 // the largest single lowering
}

// Frames returns the frame of every function that lowers the stack
// pointer, largest first. The stack pointer is the global named
// __stack_pointer in the name section, or global 0 (wasm-ld's place for
// it) when the module has no global names.
func Frames(b []byte) ([]Frame, error) {
	ss, err := Parse(b)
	if err != nil {
		return nil, err
	}
	var imported uint32
	var code []byte
	var names map[uint32]string
	sp := uint32(0)
	for _, s := range ss {
		switch {
		case s.ID == SecImport:
			fs, err := importedFuncs(s.Data)
			if err != nil {
				return nil, fmt.Errorf("import section: %v", err)
			}
			imported = uint32(len(fs))
		case s.ID == secCode:
			code = s.Data
		case s.Name() == "name":
			var g map[uint32]string
			names, g, err = nameMaps(s.Data)
			if err != nil {
				return nil, fmt.Errorf("name section: %w", err)
			}
			for i, n := range g {
				if n == "__stack_pointer" {
					sp = i
				}
			}
		}
	}
	if code == nil {
		return nil, errors.New("no code section")
	}
	r := &rd{b: code}
	var out []Frame
	for i, n := 0, r.index(); i < n && r.err == nil; i++ {
		body := r.payload()
		if r.err != nil {
			return nil, fmt.Errorf("code entry %d cut short", i)
		}
		f, err := bodyFrame(body, sp)
		if err != nil {
			return nil, fmt.Errorf("function %d: %v", imported+uint32(i), err)
		}
		if f.Bytes > 0 {
			f.Func = imported + uint32(i)
			f.Name = names[f.Func]
			out = append(out, f)
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Bytes > out[j].Bytes })
	return out, nil
}

const secCode = 10

// nameMaps reads the function names (subsection 1) and the global names
// (subsection 7) of a name section.
func nameMaps(b []byte) (funcs, globals map[uint32]string, err error) {
	r := &rd{b: b}
	r.name()
	funcs, globals = map[uint32]string{}, map[uint32]string{}
	for r.i < len(r.b) && r.err == nil {
		id := r.byte()
		body := rd{b: r.payload()}
		if id == 1 || id == 7 {
			m := funcs
			if id == 7 {
				m = globals
			}
			for c := body.u(); c > 0 && body.err == nil; c-- {
				idx := uint32(body.index())
				m[idx] = body.name()
			}
			if body.err != nil {
				return nil, nil, body.err
			}
		}
	}
	return funcs, globals, r.err
}

// op is one decoded instruction: its opcode (prefixed ones get the prefix
// in the high bits) and, for i32.const, its value.
type op struct {
	code uint32
	val  int64
}

const (
	opGlobalSet = 0x24
	opI32Const  = 0x41
	opI32Add    = 0x6a
	opI32Sub    = 0x6b
)

// bodyFrame decodes one function body and sums its stack pointer
// lowerings.
func bodyFrame(b []byte, sp uint32) (Frame, error) {
	r := &rd{b: b}
	for groups := r.u(); groups > 0 && r.err == nil; groups-- {
		r.u()
		r.valtype()
	}
	var f Frame
	var last [6]op // the instructions before the current one, newest last
	for r.i < len(r.b) && r.err == nil {
		o, err := r.instr()
		if err != nil {
			return f, err
		}
		if o.code == opGlobalSet && uint32(o.val) == sp {
			if n := lowering(last[:]); n > 0 {
				f.Bytes += n
				f.Largest = max(f.Largest, n)
			}
		}
		copy(last[:], last[1:])
		last[len(last)-1] = o
	}
	return f, r.err
}

// lowering is N when the instructions before a global.set of the stack
// pointer end in "i32.const N; i32.sub" or "i32.const -N; i32.add" with at
// most three instructions after it, else 0.
func lowering(last []op) int64 {
	for k := len(last) - 1; k >= 1 && k >= len(last)-4; k-- {
		c := last[k-1]
		if c.code != opI32Const {
			continue
		}
		switch last[k].code {
		case opI32Sub:
			if c.val > 0 {
				return c.val
			}
		case opI32Add:
			if c.val < 0 {
				return -c.val
			}
		}
	}
	return 0
}

// valtype skips a value type: one byte, or a reference type with a heap
// type (0x63, 0x64).
func (r *rd) valtype() {
	if t := r.byte(); t == 0x63 || t == 0x64 {
		r.sleb()
	}
}

func (r *rd) blocktype() {
	if r.i >= len(r.b) {
		r.fail()
		return
	}
	switch c := r.b[r.i]; {
	case c == 0x40 || c >= 0x6f && c <= 0x7f:
		r.i++
	case c == 0x63 || c == 0x64:
		r.i++
		r.sleb()
	default:
		r.sleb() // a type index, as s33
	}
}

func (r *rd) memarg() {
	if align := r.u(); align&0x40 != 0 {
		r.u() // memory index (multi-memory)
	}
	r.u()
}

// instr decodes one instruction and skips its immediates. Opcodes that
// marmot's wasm output does not use (GC, stringref) are an error, so that
// an unknown encoding is never misread.
func (r *rd) instr() (op, error) {
	c := r.byte()
	o := op{code: uint32(c)}
	switch {
	case c <= 0x01, c == 0x05, c == 0x0a, c == 0x0b, c == 0x0f, c == 0x19, c == 0x1a, c == 0x1b,
		c >= 0x45 && c <= 0xc4, c == 0xd1, c == 0xd3, c == 0xd4:
	case c >= 0x02 && c <= 0x04, c == 0x06:
		r.blocktype()
	case c == 0x07, c == 0x08, c == 0x09, c == 0x0c, c == 0x0d, c == 0x10, c == 0x12, c == 0x14, c == 0x15,
		c == 0x18, c >= 0x20 && c <= 0x26, c == 0xd2, c == 0xd5, c == 0xd6:
		v := r.u()
		if c == opGlobalSet {
			o.val = int64(v)
		}
	case c == 0x0e:
		for n := r.u(); n > 0 && r.err == nil; n-- {
			r.u()
		}
		r.u()
	case c == 0x11, c == 0x13:
		r.u()
		r.u()
	case c == 0x1c:
		for n := r.u(); n > 0 && r.err == nil; n-- {
			r.valtype()
		}
	case c == 0x1f:
		r.blocktype()
		for n := r.u(); n > 0 && r.err == nil; n-- {
			if k := r.byte(); k <= 1 {
				r.u()
			}
			r.u()
		}
	case c >= 0x28 && c <= 0x3e:
		r.memarg()
	case c == 0x3f, c == 0x40:
		r.u()
	case c == opI32Const:
		o.val = r.sleb()
		o.val = int64(int32(o.val))
	case c == 0x42:
		r.sleb()
	case c == 0x43:
		r.i += 4
	case c == 0x44:
		r.i += 8
	case c == 0xd0:
		r.blocktype() // a heap type, encoded as s33 like a block type
	case c == 0xfc:
		sub := r.u()
		o.code = 0xfc<<8 | uint32(sub)
		switch {
		case sub <= 7:
		case sub == 8, sub == 10, sub == 12, sub == 14:
			r.u()
			r.u()
		case sub <= 17:
			r.u()
		default:
			return o, fmt.Errorf("opcode 0xfc %d at %d", sub, r.i)
		}
	case c == 0xfd:
		sub := r.u()
		o.code = 0xfd<<8 | uint32(sub)
		switch {
		case sub <= 11, sub == 92, sub == 93:
			r.memarg()
		case sub == 12, sub == 13:
			r.i += 16
		case sub >= 21 && sub <= 34:
			r.i++
		case sub >= 84 && sub <= 91:
			r.memarg()
			r.i++
		case sub <= 0x113:
		default:
			return o, fmt.Errorf("opcode 0xfd %d at %d", sub, r.i)
		}
	case c == 0xfe:
		sub := r.u()
		o.code = 0xfe<<8 | uint32(sub)
		if sub == 3 {
			r.i++
		} else {
			r.memarg()
		}
	default:
		return o, fmt.Errorf("opcode %#x at %d", c, r.i-1)
	}
	if r.i > len(r.b) {
		r.fail()
	}
	return o, r.err
}
