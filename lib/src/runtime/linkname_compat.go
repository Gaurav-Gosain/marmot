package runtime

import "unsafe"

// Runtime functions gc makes linkable for packages outside the standard
// library (its hall of shame, go.dev/issue/67401; tests/std/linknames.txt
// lists them all). Each has gc's signature, and a whole-program build emits
// it only when a program pulls it (codegen compatPushes).

// compat_noescape hides a pointer from escape analysis (bytedance/gopkg,
// ebitengine/purego, hamba/avro, puzpuzpuz/xsync and others). marmot's
// analysis does not look into a pulled function, so the result escapes for
// marmot; the value is p.
//
//go:linkname compat_noescape runtime.noescape
func compat_noescape(p unsafe.Pointer) unsafe.Pointer {
	x := uintptr(p)
	return unsafe.Pointer(x ^ 0)
}

// compat_sync_runtime_canSpin reports whether spin round i of a lock is
// worthwhile (livekit/protocol, gvisor).
//
//go:linkname compat_sync_runtime_canSpin sync.runtime_canSpin
func compat_sync_runtime_canSpin(i int) bool { return canSpin(i) }

// compat_sync_runtime_doSpin spins for one round, as gc's does (30 pause
// hints).
//
//go:linkname compat_sync_runtime_doSpin sync.runtime_doSpin
func compat_sync_runtime_doSpin() { procyield(30) }

// compat_atomicwb is the write barrier of a pointer store that the caller
// makes itself, atomically and without a barrier, right after this call
// (bytedance/gopkg, songzhibin97/gkit). While a concurrent cycle marks,
// the C core (rt_atomicwb) shades the old and the new pointer, as gc's
// atomicwb does, so a card rescan that runs between this call and the store
// finds new marked already. The slot's card is dirtied too, as a compiled
// store dirties it. With the world-stopped collector neither matters.
//
//go:linkname compat_atomicwb runtime.atomicwb
func compat_atomicwb(ptr *unsafe.Pointer, new unsafe.Pointer) {
	rt_atomicwb(ptr, new)
}

// gc's symbol table functions that phuslu/log pulls to read the caller's
// file, line and function name without runtime.Caller's cost. The puller
// declares gc's types (funcInfo, _func, srcFunc, inlineUnwinder), reads
// three fields of _func itself (nameOff, startLine, funcID) and hands them
// back to srcFunc.name with funcInfo's datap. marmot's pc table has another
// format, so findfunc returns a _func in gc's layout inside a record of its
// own: datap points at the record, which holds the entry address and the
// names that nameOff indexes (0 the function, 1 an inlined call). There are
// no globals, so a program that pulls none of these has nothing of them;
// a findfunc call allocates one record.

// gcFunc is gc's runtime._func (40 bytes).
type gcFunc = struct {
	entryOff    uint32
	nameOff     int32 // marmot: index into the record's names
	args        int32
	deferreturn uint32
	pcsp        uint32
	pcfile      uint32
	pcln        uint32
	npcdata     uint32
	cuOffset    uint32
	startLine   int32
	funcID      uint8
	flag        uint8
	_           [1]byte
	nfuncdata   uint8
}

// gcFuncInfo is gc's runtime.funcInfo.
type gcFuncInfo = struct {
	fn    *gcFunc
	datap unsafe.Pointer // marmot: *compatRecord
}

// gcSrcFunc is gc's runtime.srcFunc.
type gcSrcFunc = struct {
	datap     unsafe.Pointer
	nameOff   int32
	startLine int32
	funcID    uint8
}

// gcInlinedCall is gc's runtime.inlinedCall.
type gcInlinedCall = struct {
	funcID    uint8
	_         [3]byte
	nameOff   int32
	parentPc  int32
	startLine int32
}

// gcInlineUnwinder and gcInlineFrame are gc's runtime.inlineUnwinder and
// inlineFrame.
type gcInlineUnwinder = struct {
	f       gcFuncInfo
	inlTree unsafe.Pointer
}

type gcInlineFrame = struct {
	pc    uintptr
	index int32
}

// compatRecord is what a funcInfo made by compat_findfunc points at.
type compatRecord = struct {
	magic uint64 // compatMagic: srcFunc.name reads only records made here
	fn    gcFunc
	entry uintptr
	names [2]string     // the function's, then the innermost inlined call's
	inl   gcInlinedCall // the inline tree of newInlineUnwinder, one entry
}

const compatMagic = 0x6d61726d6f74666e // "marmotfn"

func compatFrameName(f *pcInfo) string {
	if s := entryName(f); s != "" {
		return s
	}
	return f.namePrefix + f.name
}

func compatRecordOf(f gcFuncInfo) *compatRecord {
	r := (*compatRecord)(f.datap)
	if f.fn == nil || r == nil || r.magic != compatMagic {
		return nil
	}
	return r
}

// compat_findfunc describes the function that holds pc (the outermost one
// when calls were inlined), or a funcInfo with a nil _func.
//
//go:linkname compat_findfunc runtime.findfunc
func compat_findfunc(pc uintptr) gcFuncInfo {
	var fr [maxInlineDepth]pcInfo
	n := pcFrames(pc, fr[:])
	if n == 0 {
		return gcFuncInfo{}
	}
	// Zeroed and scanned conservatively: a typed allocation would give
	// compatRecord a type descriptor, listed in every program's type links.
	r := (*compatRecord)(mallocConservative(unsafe.Sizeof(compatRecord{})))
	r.magic, r.entry = compatMagic, fr[n-1].entry
	r.names[0] = compatFrameName(&fr[n-1])
	r.fn.entryOff = uint32(r.entry)
	return gcFuncInfo{&r.fn, unsafe.Pointer(r)}
}

// compat_funcInfo_entry is gc's funcInfo.entry: the function's entry
// address.
//
//go:linkname compat_funcInfo_entry runtime.funcInfo.entry
func compat_funcInfo_entry(f gcFuncInfo) uintptr {
	if r := compatRecordOf(f); r != nil {
		return r.entry
	}
	return 0
}

// compat_funcline1 is the file and line of targetpc (in the innermost
// inlined call there, as gc's).
//
//go:linkname compat_funcline1 runtime.funcline1
func compat_funcline1(f gcFuncInfo, targetpc uintptr, strict bool) (file string, line int32) {
	info, ok := pcLookup(targetpc)
	if !ok {
		return "?", 0
	}
	return info.filePrefix + info.file, int32(info.line)
}

// compat_newInlineUnwinder describes the innermost frame at pc: index -1
// when pc is in f's own code, else index 0 of a one-entry inline tree
// whose call names the inlined function (nameOff 1).
//
//go:linkname compat_newInlineUnwinder runtime.newInlineUnwinder
func compat_newInlineUnwinder(f gcFuncInfo, pc uintptr) (gcInlineUnwinder, gcInlineFrame) {
	r := compatRecordOf(f)
	var fr [maxInlineDepth]pcInfo
	if n := pcFrames(pc, fr[:]); r == nil || n < 2 {
		return gcInlineUnwinder{f: f}, gcInlineFrame{pc: pc, index: -1}
	}
	r.names[1] = compatFrameName(&fr[0])
	r.inl = gcInlinedCall{nameOff: 1}
	return gcInlineUnwinder{f, unsafe.Pointer(&r.inl)}, gcInlineFrame{pc: pc, index: 0}
}

// compat_srcFunc_name is gc's srcFunc.name: the name that a _func or
// inlined call made above names.
//
//go:linkname compat_srcFunc_name runtime.srcFunc.name
func compat_srcFunc_name(s gcSrcFunc) string {
	r := (*compatRecord)(s.datap)
	if r == nil || r.magic != compatMagic || s.nameOff < 0 || int(s.nameOff) >= len(r.names) {
		return ""
	}
	return r.names[s.nameOff]
}

// compat_reflect_growslice is gc's reflect.growslice (cloudwego/dynamicgo):
// slices.Grow for reflect, where the caller makes sure that
// old.len+num > old.cap. The memory of old[old.len:old.cap] is kept, the
// new elements past old.cap are zero, and the result has old's length.
//
//go:linkname compat_reflect_growslice reflect.growslice
func compat_reflect_growslice(et *_type, old slice, num int) slice {
	num -= old.cap - old.len // keep the memory of old[old.len:old.cap]
	s := growslice(et, old.array, old.cap, old.cap, old.cap+num)
	// growslice leaves [old.cap, len) for the caller of append to write.
	if et.ptrdata == 0 {
		memclrNoHeapPointers(unsafe.Add(s.array, uintptr(old.cap)*et.size), uintptr(s.len-old.cap)*et.size)
	}
	s.len = old.len
	return s
}

// compat_stringHash is gc's runtime.stringHash (k14s/starlark-go): the
// hash of s with seed, as maps hash strings.
//
//go:linkname compat_stringHash runtime.stringHash
func compat_stringHash(s string, seed uintptr) uintptr {
	return strhash(unsafe.Pointer(&s), seed)
}

// compat_add is gc's runtime.add (fortio.org/log): p advanced by x bytes.
//
//go:linkname compat_add runtime.add
func compat_add(p unsafe.Pointer, x uintptr) unsafe.Pointer {
	return unsafe.Add(p, x)
}
