package runtime

import "unsafe"

// Functions gc's runtime pushes into reflect with //go:linkname for packages
// outside the standard library that pull them: modern-go/reflect2 (json-iterator,
// the Prometheus client), goccy/go-json, wI2L/jettison and others (gc's "hall of
// shame", go.dev/issue/67401). marmot's reflect pulls its runtime entry points
// under their runtime names, so the reflect.X symbols are free for these. Each
// has gc's signature: a puller declares it, and the codegen linkname check
// compares the two.

// linknameIter is gc's compatibility map iterator. A puller allocates the
// pre-Go 1.24 hiter (12 words: 8 pointers, then scalars) and reads key and
// elem from its first two words. This struct is smaller and keeps pointers in
// the pointer words; the real iterator is allocated separately. A
// whole-program build emits these functions only when the program pulls
// them (codegen dropUnusedPushes).
//
// An alias of an unnamed struct: a named type would get a type descriptor
// in every program, also when the functions below are dropped.
type linknameIter = struct {
	key  unsafe.Pointer
	elem unsafe.Pointer
	typ  *maptype // non-nil after mapiterinit (gonum checks it)
	it   *hiter
}

//go:linkname reflect_mapiterinit reflect.mapiterinit
func reflect_mapiterinit(t *maptype, m *hmap, it *linknameIter) {
	it.typ = t
	// Zeroed, scanned conservatively: no type descriptor for hiter, which
	// the compiled code never allocates on the heap.
	it.it = (*hiter)(mallocConservative(unsafe.Sizeof(hiter{})))
	mapiterinit(t, m, it.it)
	it.key, it.elem = it.it.key, it.it.elem
}

//go:linkname reflect_mapiternext reflect.mapiternext
func reflect_mapiternext(it *linknameIter) {
	mapiternext(it.it)
	it.key, it.elem = it.it.key, it.it.elem
}

//go:linkname reflect_mapiterkey reflect.mapiterkey
func reflect_mapiterkey(it *linknameIter) unsafe.Pointer { return it.it.key }

//go:linkname reflect_mapiterelem reflect.mapiterelem
func reflect_mapiterelem(it *linknameIter) unsafe.Pointer { return it.it.elem }

// reflect_mapaccess returns nil for a missing key.
//
//go:linkname reflect_mapaccess reflect.mapaccess
func reflect_mapaccess(t *maptype, m *hmap, key unsafe.Pointer) unsafe.Pointer {
	e, ok := mapaccess2(t, m, key)
	if !ok {
		return nil
	}
	return e
}

//go:linkname reflect_mapaccess_faststr reflect.mapaccess_faststr
func reflect_mapaccess_faststr(t *maptype, m *hmap, key string) unsafe.Pointer {
	e, ok := mapaccess2_faststr(t, m, key)
	if !ok {
		return nil
	}
	return e
}

// reflect.mapassign is a function of gc's reflect (it calls mapassign0);
// both store elem under key.
//
//go:linkname reflect_mapassign reflect.mapassign
func reflect_mapassign(t *maptype, m *hmap, key, elem unsafe.Pointer) {
	typedmemmove(t.elem, mapassign(t, m, key), elem)
}

//go:linkname reflect_mapassign0 reflect.mapassign0
func reflect_mapassign0(t *maptype, m *hmap, key, elem unsafe.Pointer) {
	typedmemmove(t.elem, mapassign(t, m, key), elem)
}

//go:linkname reflect_mapassign_faststr0 reflect.mapassign_faststr0
func reflect_mapassign_faststr0(t *maptype, m *hmap, key string, elem unsafe.Pointer) {
	typedmemmove(t.elem, mapassign_faststr(t, m, key), elem)
}

//go:linkname reflect_maplen reflect.maplen
func reflect_maplen(m *hmap) int {
	if m == nil {
		return 0
	}
	return m.count
}

//go:linkname reflect_typedmemmove reflect.typedmemmove
func reflect_typedmemmove(t *_type, dst, src unsafe.Pointer) { typedmemmove(t, dst, src) }

//go:linkname reflect_typedmemclr reflect.typedmemclr
func reflect_typedmemclr(t *_type, p unsafe.Pointer) { typedmemclr(t, p) }

//go:linkname reflect_typedslicecopy reflect.typedslicecopy
func reflect_typedslicecopy(et *_type, dst, src slice) int {
	return typedslicecopy(et, dst.array, dst.len, src.array, src.len)
}

//go:linkname reflect_unsafe_New reflect.unsafe_New
func reflect_unsafe_New(t *_type) unsafe.Pointer { return newobject(t) }

//go:linkname reflect_unsafe_NewArray reflect.unsafe_NewArray
func reflect_unsafe_NewArray(t *_type, n int) unsafe.Pointer { return newarray(t, n) }

//go:linkname reflect_ifaceE2I reflect.ifaceE2I
func reflect_ifaceE2I(inter *interfacetype, e eface, dst *iface) {
	*dst = iface{assertE2I(inter, e.typ), e.data}
}

//go:linkname reflect_makemap reflect.makemap
func reflect_makemap(t *maptype, cap int) *hmap { return makemap(t, cap) }

// reflect_typelinks gives gc's view of the type links: per module a base
// and the offsets of the unnamed composite types from it (reflect2 builds
// its type-by-name map from these with resolveTypeOff). marmot has one
// list of descriptor pointers (section marmot_tlinks); the base is the
// lowest of them, and a descriptor more than 2 GB above it is left out.
//
//go:linkname reflect_typelinks reflect.typelinks
func reflect_typelinks() ([]unsafe.Pointer, [][]int32) {
	var n int
	p := gccompatTypelinks(&n)
	if p == nil || n == 0 {
		return nil, nil
	}
	ts := unsafe.Slice((*unsafe.Pointer)(p), n)
	base := ts[0]
	for _, t := range ts {
		if uintptr(t) < uintptr(base) {
			base = t
		}
	}
	// Built from raw memory and runtime's own slice header: make, slice
	// literals or typed stores of []int32 would need type descriptors that
	// every program would then get from the runtime object.
	op := mallocgc(uintptr(n)*4, nil)
	k := 0
	for _, t := range ts {
		if d := uintptr(t) - uintptr(base); d <= 1<<31-1 {
			*(*int32)(unsafe.Add(op, uintptr(k)*4)) = int32(d)
			k++
		}
	}
	bp := mallocConservative(unsafe.Sizeof(base))
	*(*unsafe.Pointer)(bp) = base
	sp := (*slice)(mallocConservative(unsafe.Sizeof(slice{})))
	sp.array, sp.len, sp.cap = op, k, n
	bases := slice{array: bp, len: 1, cap: 1}
	all := slice{array: unsafe.Pointer(sp), len: 1, cap: 1}
	return *(*[]unsafe.Pointer)(unsafe.Pointer(&bases)), *(*[][]int32)(unsafe.Pointer(&all))
}

// reflect_resolveTypeOff resolves an offset from a base reflect_typelinks
// returned.
//
//go:linkname reflect_resolveTypeOff reflect.resolveTypeOff
func reflect_resolveTypeOff(rtype unsafe.Pointer, off int32) unsafe.Pointer {
	return unsafe.Add(rtype, off)
}
