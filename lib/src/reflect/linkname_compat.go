package reflect

import (
	"internal/rtabi"
	"unsafe"
)

// Functions gc's reflect has that packages outside the standard library pull
// with //go:linkname and marmot's reflect does not: for goccy/go-json the
// method (*rtype).ptrTo, ifaceIndir and rtypeOff; typesByString. Each has gc's signature, and a whole-program build emits it only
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

// compat_typesByString returns the descriptors of the unnamed composite
// types with type string s that the program has (aristanetworks/goarista,
// fortio.org/log). gc's comes from its typelinks; marmot's from the same
// list of unnamed composite types (section marmot_tlinks). A descriptor the
// list holds twice is returned once.
//
//go:linkname compat_typesByString reflect.typesByString
func compat_typesByString(s string) []*rtabi.Type {
	var ret []*rtabi.Type
	typelinksFind(s, func(t *rtabi.Type) bool {
		ret = append(ret, t)
		return false
	})
	return ret
}

// compat_add is gc's reflect.add (vmware/govmomi,
// pinpoint-apm/pinpoint-go-agent): p advanced by x bytes; whySafe is
// documentation.
//
//go:linkname compat_add reflect.add
func compat_add(p unsafe.Pointer, x uintptr, whySafe string) unsafe.Pointer {
	return unsafe.Add(p, x)
}
