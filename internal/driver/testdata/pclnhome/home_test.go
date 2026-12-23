package runtime

import (
	"encoding/binary"
	"testing"
	"unsafe"
)

// homeTable is a version 3 table of 257 files: main.f, whose code has the
// lines 0:42, 256:42 and 0:42+1<<24 (file:line) at offsets 0, 8 and 16, and
// one caller for each of these lines. All the code of a caller is main.g,
// inlined in main.f at that line, inlined in the caller.
func homeTable() (data []byte, callers []uintptr) {
	uv := binary.AppendUvarint
	str := []byte("\x01main.f\x00\x01main.g\x00\x01main.caller\x00\x01x.go\x00")
	const nameF, nameG, nameCaller, fileX = 0, 8, 16, 29
	sites := [][2]uint64{{0, 42}, {256, 42}, {0, 42 + 1<<24}}

	lines := uv(uv(uv(nil, 2), 42), 0)
	lines = uv(uv(uv(lines, 8), 1<<1), 256)         // same line, another file
	lines = uv(uv(uv(lines, 8), (1<<24*2+1)<<1), 0) // 1<<24 lines on, the first file
	callerLines := uint32(len(lines))
	lines = uv(uv(uv(lines, 0), 1), 0)
	funcs := []uint32{0, nameF, 0}
	var idx []uint32
	var inl []byte
	for i, s := range sites {
		start := uint32(24 + 16*i)
		funcs = append(funcs, start, nameCaller, callerLines)
		callers = append(callers, uintptr(start)+4)
		idx = append(idx, uint32(i+1), uint32(len(inl)))
		inl = uv(inl, 2)
		inl = uv(uv(uv(uv(inl, 0), nameF), 0), 7)       // main.f, called by the function
		inl = uv(uv(uv(uv(inl, 1), nameG), s[0]), s[1]) // main.g, called by main.f
		inl = uv(uv(uv(uv(inl, 1), 0), 16), 2)          // one range: all the code is main.g
	}
	files := make([]uint32, 257)
	for i := range files {
		files[i] = fileX
	}

	const hdr = 72
	funcOff := uint32(hdr)
	fileOff := funcOff + 4*uint32(len(funcs))
	idxOff := fileOff + 4*uint32(len(files))
	lineOff := idxOff + 4*uint32(len(idx))
	inlOff := lineOff + uint32(len(lines))
	strOff := inlOff + uint32(len(inl))
	data = append(data, "MRMTPCLN"...)
	head := []uint32{3, uint32(len(funcs) / 3), uint32(len(files)), 0, 0, 1, uint32(24 + 16*len(sites)),
		funcOff, fileOff, strOff, strOff, lineOff, strOff, uint32(len(sites)), idxOff, inlOff}
	for _, part := range [][]uint32{head, funcs, files, idx} {
		for _, v := range part {
			data = binary.LittleEndian.AppendUint32(data, v)
		}
	}
	data = append(append(append(data, lines...), inl...), str...)
	return data, callers
}

// TestPclnHomePCKey: homePC's cache keeps calls apart whose files are 256
// numbers apart, or whose lines are 1<<24 apart. It kept 8 bits of the file
// and 24 of the line, so the call looked up second got the pc of the first,
// and FuncForPC(pc).FileLine(pc) disagreed with runtime.Caller. Bug class: a
// cache key that drops bits of what the result depends on.
func TestPclnHomePCKey(t *testing.T) {
	data, callers := homeTable()
	const base = 0x100000
	want := []uintptr{1, 9, 17}
	for _, order := range [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		var tab pclnTable
		if !tab.init(unsafe.Pointer(&data[0]), uintptr(len(data)), base) || tab.ninl != 3 {
			t.Fatal("init failed")
		}
		for round := range 2 { // the second round can hit the cache
			for _, i := range order {
				pc, ok := tab.homePC(base+callers[i], 1)
				if !ok || pc != base+want[i] {
					t.Errorf("order %v, round %d, call %d: homePC gives offset %d (%v), want %d", order, round, i, pc-base, ok, want[i])
				}
			}
		}
	}
}
