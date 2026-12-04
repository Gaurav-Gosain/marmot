package main

// vmware/govmomi's pull of reflect.add and fortio.org/log's of runtime.add,
// with their declarations.

import (
	"fmt"
	_ "reflect"
	"unsafe"
)

//go:linkname reflectAdd reflect.add
func reflectAdd(p unsafe.Pointer, x uintptr, whySafe string) unsafe.Pointer

//go:linkname runtimeAdd runtime.add
func runtimeAdd(p unsafe.Pointer, x uintptr) unsafe.Pointer

func main() {
	a := [4]int32{10, 20, 30, 40}
	p := unsafe.Pointer(&a[0])
	fmt.Println(*(*int32)(reflectAdd(p, 8, "a[2]")), *(*int32)(runtimeAdd(p, 12)), *(*int32)(runtimeAdd(p, 0)))
}
