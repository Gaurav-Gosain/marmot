package wasmfile

import (
	"strings"
	"testing"
)

// module builds a module with one imported function, the given function
// bodies, and a name section naming the functions and global 1 as
// __stack_pointer (so the test also checks that the reader finds the
// stack pointer by name).
func module(bodies ...[]byte) []byte {
	sec := func(id byte, data []byte) Section { return Section{id, data} }
	imp := appendUleb(nil, 1)
	imp = appendName(imp, "env")
	imp = appendName(imp, "f")
	imp = append(imp, 0, 0) // func, type 0
	code := appendUleb(nil, uint64(len(bodies)))
	for _, b := range bodies {
		body := append([]byte{0}, b...) // no locals
		code = appendUleb(code, uint64(len(body)))
		code = append(code, body...)
	}
	funcs := appendUleb(nil, uint64(len(bodies)))
	for i := range bodies {
		funcs = appendUleb(funcs, uint64(i+1))
		funcs = appendName(funcs, "fn"+string(rune('a'+i)))
	}
	globals := appendUleb(nil, 1)
	globals = appendUleb(globals, 1)
	globals = appendName(globals, "__stack_pointer")
	names := appendName(nil, "name")
	names = append(names, 1)
	names = appendUleb(names, uint64(len(funcs)))
	names = append(names, funcs...)
	names = append(names, 7)
	names = appendUleb(names, uint64(len(globals)))
	names = append(names, globals...)
	return Encode([]Section{sec(SecImport, imp), sec(secCode, code), sec(SecCustom, names)})
}

func i32(v int64) []byte { return appendSleb([]byte{opI32Const}, v) }

func cat(parts ...[]byte) []byte {
	var b []byte
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

var (
	spGet = []byte{0x23, 1}
	spSet = []byte{opGlobalSet, 1}
	sub   = []byte{opI32Sub}
	add   = []byte{opI32Add}
	end   = []byte{0x0b}
)

func TestFrames(t *testing.T) {
	m := module(
		// fna: a prologue of 64 bytes, a dynamic object of -(-32) bytes
		// with a local.tee between, and the epilogue's restore, which
		// raises the stack pointer and does not count.
		cat(spGet, i32(64), sub, []byte{0x22, 0}, spSet,
			[]byte{0x20, 0}, i32(-32), add, []byte{0x22, 0, 0x22, 1}, spSet,
			[]byte{0x20, 0}, i32(96), add, spSet, end),
		// fnb: no frame; a store of global 0 (not the stack pointer) and
		// an i32.const inside a memarg-bearing load do not count.
		cat(i32(4096), []byte{0x28, 2, 0}, i32(16), sub, []byte{opGlobalSet, 0}, end),
		// fnc: a larger frame behind blocks, a call and a br_table.
		cat([]byte{0x02, 0x40, 0x10, 0}, []byte{0x0e, 2, 0, 0, 0},
			spGet, i32(5000), sub, spSet, []byte{0x0b}, end),
	)
	fs, err := Frames(m)
	if err != nil {
		t.Fatal(err)
	}
	type want struct {
		name           string
		bytes, largest int64
	}
	var got []want
	for _, f := range fs {
		got = append(got, want{f.Name, f.Bytes, f.Largest})
	}
	exp := []want{{"fnc", 5000, 5000}, {"fna", 96, 64}}
	if len(got) != len(exp) || got[0] != exp[0] || got[1] != exp[1] {
		t.Fatalf("frames %v, want %v", got, exp)
	}
	if fs[0].Func != 3 || fs[1].Func != 1 {
		t.Errorf("function indices %d, %d, want 3 and 1 (one import)", fs[0].Func, fs[1].Func)
	}
}

// An opcode the reader does not know is an error, never a misread.
func TestFramesUnknownOpcode(t *testing.T) {
	_, err := Frames(module(cat([]byte{0xfb, 0}, end)))
	if err == nil || !strings.Contains(err.Error(), "opcode 0xfb") {
		t.Fatalf("err %v, want an unknown opcode", err)
	}
}
