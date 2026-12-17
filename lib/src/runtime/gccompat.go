package runtime

import "unsafe"

// gc-compatible runtime entry points for packages outside the standard
// library that pull runtime functions with gc's signatures
// (ugorji/go/codec: growslice, makemap, mallocgc, mapiterinit,
// mapiternext). marmot's functions of those names have other signatures
// or another iterator layout, and generated code and the backend call them
// by name, so the compatible ones live under "<target>@gccompat[N]". Codegen
// sends a pull from outside the standard library to the function here
// whose lowered signature matches it (codegen gcCompat); with none, the
// build fails. The traceback table drops the @ suffix (marmot-pcln
// gcName), so a frame prints the gc name. A whole-program build emits these
// only when a pull names them.

//go:linkname gccompat_growslice runtime.growslice@gccompat
func gccompat_growslice(oldPtr unsafe.Pointer, newLen, oldCap, num int, et *_type) slice {
	return growslice(et, oldPtr, newLen-num, oldCap, newLen)
}

// gc's makemap may take a preallocated hmap (h); marmot's maps are not gc's.
//
//go:linkname gccompat_makemap runtime.makemap@gccompat
func gccompat_makemap(t *maptype, hint int, h unsafe.Pointer) *hmap {
	if h != nil {
		throw("makemap: marmot cannot use a preallocated gc hmap (h != nil)")
	}
	return makemap(t, hint)
}

// marmot's mallocgc always zeroes; a nil typ is noscan, as in gc.
//
//go:linkname gccompat_mallocgc runtime.mallocgc@gccompat
func gccompat_mallocgc(size uintptr, typ *_type, needzero bool) unsafe.Pointer {
	if typ != nil && typ.size > size {
		// rt_alloc's element size must not pass its size: on wasm the
		// size is checked to fit in 32 bits and the element size is not
		// (verify/csize TestAllocCalls). Code outside the runtime does
		// not promise that; scan such a block conservatively.
		return mallocConservative(size)
	}
	return mallocgc(size, typ)
}

// The iterator is gc's linknameIter (runtime/linkname_reflect.go): the
// puller's buffer is sized for gc's layout. The code repeats the reflect
// shims': a helper shared by both would be a runtime function, which every
// program emits.
//
//go:linkname gccompat_mapiterinit runtime.mapiterinit@gccompat
func gccompat_mapiterinit(t *maptype, m *hmap, it *linknameIter) {
	it.typ = t
	it.it = (*hiter)(mallocConservative(unsafe.Sizeof(hiter{})))
	mapiterinit(t, m, it.it)
	it.key, it.elem = it.it.key, it.it.elem
}

//go:linkname gccompat_mapiternext runtime.mapiternext@gccompat
func gccompat_mapiternext(it *linknameIter) {
	mapiternext(it.it)
	it.key, it.elem = it.it.key, it.it.elem
}

// ugorji declares mapiternext with a result (gc's has none, so it reads a
// stale register there); this one returns the key.
//
//go:linkname gccompat_mapiternext1 runtime.mapiternext@gccompat1
func gccompat_mapiternext1(it *linknameIter) unsafe.Pointer {
	mapiternext(it.it)
	it.key, it.elem = it.it.key, it.it.elem
	return it.key
}

// The pointer-keyed variants have no marmot counterpart: the key's bits go
// to the integer-keyed ones.
//
//go:linkname gccompat_mapassign_fast32ptr runtime.mapassign_fast32ptr@gccompat
func gccompat_mapassign_fast32ptr(t *maptype, m *hmap, key unsafe.Pointer) unsafe.Pointer {
	return mapassign_fast32(t, m, uint32(uintptr(key)))
}

//go:linkname gccompat_mapassign_fast64ptr runtime.mapassign_fast64ptr@gccompat
func gccompat_mapassign_fast64ptr(t *maptype, m *hmap, key unsafe.Pointer) unsafe.Pointer {
	return mapassign_fast64(t, m, uint64(uintptr(key)))
}

// gccompatTypelinks is the C core's list of type descriptors
// (marmot_tlinks), for reflect_typelinks in linkname_reflect.go.
//
//go:linkname gccompatTypelinks rt_typelinks
//go:noescape
func gccompatTypelinks(n *int) unsafe.Pointer
