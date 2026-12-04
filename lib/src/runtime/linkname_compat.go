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
