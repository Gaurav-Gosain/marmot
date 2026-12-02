// cgo: C functions taken as values in Go (C.f, gccgo-mode cgo's Cfpvar), an
// exported Go function and a libc function, passed back to C as callbacks.
// go-sqlite3 passes C.callbackTrampoline and others this way. (gc cannot
// take a static C function as a value: it has no symbol.)
package main

/*
#include <stdint.h>
#include <stdlib.h>
extern int goAdd(int, int);
typedef int (*binop)(int, int);
typedef int (*unop)(int);
static int callIt(binop f, int a, int b) {
	if (f == 0) return -1000;
	return f(a, b);
}
static int callUn(unop f, int a) {
	if (f == 0) return -1000;
	return f(a);
}
static uintptr_t addrOf(void *f) { return (uintptr_t)f; }
static binop cAdd(void) { return goAdd; }
static unop cAbs(void) { return abs; }
*/
import "C"

import (
	"fmt"
	"unsafe"
)

//export goAdd
func goAdd(a, b C.int) C.int { return a + b }

// A package-level variable initialized from a C function value.
var absPtr = (C.unop)(C.abs)

func main() {
	add := (C.binop)(C.goAdd)
	fmt.Println("exported non-nil:", C.addrOf(unsafe.Pointer(add)) != 0)
	fmt.Println("exported callback:", C.callIt(add, 2, 3))
	fmt.Println("same as C's address:", C.addrOf(unsafe.Pointer(add)) == C.addrOf(unsafe.Pointer(C.cAdd())))
	fmt.Println("libc callback:", C.callUn(absPtr, -5), C.addrOf(unsafe.Pointer(absPtr)) == C.addrOf(unsafe.Pointer(C.cAbs())))
}
