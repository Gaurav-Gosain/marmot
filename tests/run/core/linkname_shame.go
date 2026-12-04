package main

// Pulls of symbols in gc's hall of shame (go.dev/issue/67401) that marmot
// lacked: runtime.noescape (bytedance/gopkg, purego, avro, xsync),
// sync.runtime_canSpin and runtime_doSpin (livekit, gvisor),
// reflect.typesByString (goarista, fortio). The declarations are the
// pullers'.

import (
	"fmt"
	"reflect"
	_ "sync"
	"unsafe"
)

//go:linkname noescape runtime.noescape
func noescape(p unsafe.Pointer) unsafe.Pointer

//go:linkname canSpin sync.runtime_canSpin
func canSpin(i int) bool

//go:linkname doSpin sync.runtime_doSpin
func doSpin()

//go:linkname typesByString reflect.typesByString
func typesByString(s string) []unsafe.Pointer

type point struct{ x, y int }

type eface struct{ typ, data unsafe.Pointer }

func main() {
	x := 42
	q := (*int)(noescape(unsafe.Pointer(&x)))
	*q++
	fmt.Println("noescape:", x, q == &x)

	_ = canSpin(0) // depends on the CPUs and the load
	fmt.Println("canSpin(4):", canSpin(4))
	for range 3 {
		doSpin()
	}
	fmt.Println("doSpin: ok")

	var s any = []point{{1, 2}}
	want := (*eface)(unsafe.Pointer(&s)).typ
	ts := typesByString("[]main.point")
	found := false
	for _, t := range ts {
		found = found || t == want
	}
	fmt.Println("typesByString []main.point:", len(ts), found, reflect.TypeOf(s))
	fmt.Println("typesByString none:", len(typesByString("[]main.nosuchtype")))
}
