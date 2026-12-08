// Per-site itab caches: the runtime side.
// Pure file.

package runtime

import "unsafe"

// Per-site itab caches (MARMOT_ITABCACHE=1, internal/codegen/itabcache.go).
// The compiler gives each assertion to a non-empty interface a few cache
// slots and checks them inline. A slot holds one *itab: on a hit (slot.typ is
// the dynamic type and slot.inter the asserted interface) a good itab is the
// result and a bad one (itabBad) is a cached negative result. On a miss
// the code calls assertE2ICache or assertE2I2Cache, which do what assertE2I
// and assertE2I2 do and also store the itab they found, good or bad, in the
// slot.
//
// Races: a slot is one pointer, stored and loaded atomically, to an itab
// that does not change after itabAdd publishes it. A reader sees an old or a
// new complete entry, never a type paired with the itab of another type.
//
// GC: itabs are allocated by mallocConservative and stay in itabTable for the
// whole run (no entry is ever removed), so they are always reachable from
// there. The slots are not GC roots and need not be.

// lookupItab returns the itab for (inter, typ), with flags&itabBad set when
// typ does not implement inter. It builds and publishes the itab on first
// use. getitab keeps its own copy of these steps, and this file stays
// apart from iface.go, so that builds without the cache compile to the same
// code as before.
func lookupItab(inter *interfacetype, typ *_type) *itab {
	if inter.mcount == 0 {
		throw("internal error: lookupItab with an empty interface")
	}
	var m *itab
	if t := (*itabTableType)(atomicLoadp(&itabTable)); t != nil {
		m = t.find(inter, typ)
	}
	if m == nil {
		lock(&itabLock)
		if t := (*itabTableType)(atomicLoadp(&itabTable)); t != nil {
			m = t.find(inter, typ)
		}
		if m == nil {
			n := inter.mcount
			m = (*itab)(mallocConservative(unsafe.Sizeof(itab{}) + (n-1)*ptrSize))
			m.inter = inter
			m.typ = typ
			itabInit(m)
			itabAdd(m)
		}
		unlock(&itabLock)
	}
	return m
}

// assertE2ICache is assertE2I for a site with an itab cache: it stores the
// itab it finds in *slot, then returns it or panics as assertE2I does.
func assertE2ICache(inter *interfacetype, t *_type, slot *unsafe.Pointer) *itab {
	if t == nil {
		panic(&TypeAssertionError{asserted: &inter.typ})
	}
	m := lookupItab(inter, t)
	atomicStorep(slot, unsafe.Pointer(m))
	if m.flags&itabBad != 0 {
		panic(&TypeAssertionError{concrete: t, asserted: &inter.typ, missingMethod: itabMissing(inter, t)})
	}
	return m
}

// assertE2I2Cache is assertE2I2 for a site with an itab cache: it stores the
// itab it finds in *slot, and returns it, or nil for a bad one.
func assertE2I2Cache(inter *interfacetype, t *_type, slot *unsafe.Pointer) *itab {
	if t == nil {
		return nil
	}
	m := lookupItab(inter, t)
	atomicStorep(slot, unsafe.Pointer(m))
	if m.flags&itabBad != 0 {
		return nil
	}
	return m
}
