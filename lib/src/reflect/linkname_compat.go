package reflect

import "unsafe"

// Functions gc's reflect has that goccy/go-json pulls with //go:linkname and
// marmot's reflect does not: the method (*rtype).ptrTo, ifaceIndir and
// rtypeOff. Each has gc's signature, and a whole-program build emits it only
// when a program pulls it (codegen compatPushes). The other (*rtype)
// methods goccy pulls (Align, Kind, Name and 26 more) are marmot's own.

//go:linkname compat_rtype_ptrTo reflect.(*rtype).ptrTo
func compat_rtype_ptrTo(t *rtype) *rtype { return toRType(ptrTo(&t.t)) }

//go:linkname compat_ifaceIndir reflect.ifaceIndir
func compat_ifaceIndir(t *rtype) bool { return t.t.IfaceIndir() }

// compat_rtypeOff resolves an offset from a base that runtime's
// reflect.typelinks returned (one base, offsets from it).
//
//go:linkname compat_rtypeOff reflect.rtypeOff
func compat_rtypeOff(section unsafe.Pointer, off int32) unsafe.Pointer {
	return unsafe.Add(section, off)
}
