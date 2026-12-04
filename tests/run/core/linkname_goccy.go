package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

// The declarations are goccy/go-json v0.10.5's (internal/runtime/rtype.go,
// type.go): reflect's unexported *rtype methods and functions, pulled by
// //go:linkname. Type stands for reflect's rtype.

type Type struct{}

type emptyInterface struct {
	typ *Type
	ptr unsafe.Pointer
}

func Type2RType(t reflect.Type) *Type { return (*Type)((*emptyInterface)(unsafe.Pointer(&t)).ptr) }

func typeOf(v any) *Type { return (*emptyInterface)(unsafe.Pointer(&v)).typ }

//go:linkname rtype_Kind reflect.(*rtype).Kind
//go:noescape
func rtype_Kind(*Type) reflect.Kind

//go:linkname rtype_Name reflect.(*rtype).Name
//go:noescape
func rtype_Name(*Type) string

//go:linkname rtype_String reflect.(*rtype).String
//go:noescape
func rtype_String(*Type) string

//go:linkname rtype_Size reflect.(*rtype).Size
//go:noescape
func rtype_Size(*Type) uintptr

//go:linkname rtype_NumField reflect.(*rtype).NumField
//go:noescape
func rtype_NumField(*Type) int

//go:linkname rtype_Elem reflect.(*rtype).Elem
//go:noescape
func rtype_Elem(*Type) reflect.Type

//go:linkname rtype_ptrTo reflect.(*rtype).ptrTo
//go:noescape
func rtype_ptrTo(*Type) *Type

//go:linkname ifaceIndir reflect.ifaceIndir
//go:noescape
func ifaceIndir(*Type) bool

//go:linkname typelinks reflect.typelinks
func typelinks() ([]unsafe.Pointer, [][]int32)

//go:linkname rtypeOff reflect.rtypeOff
func rtypeOff(unsafe.Pointer, int32) unsafe.Pointer

type point struct {
	X, Y int
	Name string
}

func main() {
	t := typeOf(point{})
	fmt.Println(rtype_Kind(t), rtype_Name(t), rtype_String(t), rtype_Size(t), rtype_NumField(t))
	pt := rtype_ptrTo(t)
	fmt.Println(rtype_String(pt), rtype_Kind(pt), rtype_Elem(pt).Name(), pt == typeOf(&point{}))
	fmt.Println(ifaceIndir(t), ifaceIndir(typeOf(&point{})), ifaceIndir(typeOf(map[int]int{})))

	// goccy's type cache walks the type links with rtypeOff.
	want := Type2RType(reflect.TypeOf([]point(nil)))
	found := false
	sections, offs := typelinks()
	for i, base := range sections {
		for _, off := range offs[i] {
			if (*Type)(rtypeOff(base, off)) == want {
				found = true
			}
		}
	}
	fmt.Println("typelinks has []point:", found)
}
