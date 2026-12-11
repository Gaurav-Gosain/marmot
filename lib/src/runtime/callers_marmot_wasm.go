package runtime

import "unsafe"

// rt_wasm_callers (pcln.c) writes the pcs into pc and keeps nothing.
//
//go:linkname rt_wasm_callers rt_wasm_callers
//go:noescape
func rt_wasm_callers(pc unsafe.Pointer, max int32) int32

// callers on wasm: there are no frame records to walk. A host that reports
// the wasm frames (the browser playground, runtime/core/wasm/callers.c)
// gives their pcs, innermost first; fp is not used. The frames of the walk
// itself (rt_wasm_callers and callers) and of its caller are dropped, which
// leaves what the frame walk from that caller's frame gives natively.
// C runtime frames stay, as in the native walk (callers' skip counts
// them). Without such a host there are no frames.
func callers(fp uintptr, skip int, pc []uintptr) int {
	// The walk's own frames, its caller's and skip come before pc. The
	// array holds them for every walk of the runtime (Callers and Stack
	// pass 128 entries, tracebacks 100) without allocating. Only a larger
	// pc, which Callers passes for a stack deeper than its array, takes a
	// buffer from the heap.
	var arr [144]uintptr
	buf := arr[:]
	if need := len(pc) + skip + 8; need > len(buf) {
		buf = make([]uintptr, need)
	}
	k := int(rt_wasm_callers(unsafe.Pointer(&buf[0]), int32(len(buf))))
	var fr [maxInlineDepth]pcInfo
	i := 0
	for j := 0; j < k; j++ {
		nf := pcFrames(buf[j]-1, fr[:])
		if nf > 0 && fr[nf-1].namePrefix == "runtime." && fr[nf-1].name == "callers" {
			i = j + 1
			break
		}
	}
	i++ // the caller of callers
	n := 0
	for ; i < k && n < len(pc); i++ {
		if skip > 0 {
			skip--
			continue
		}
		pc[n] = buf[i]
		n++
	}
	return n
}
