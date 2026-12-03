package main

import (
	"fmt"
	"runtime"
	"sort"
	"unsafe"
)

// The declarations are ugorji/go/codec v1.3.1's (helper_unsafe.go,
// helper_unsafe_compiler_gc.go, goversion_swissmap_unsafe.go): gc's
// signatures for runtime functions that marmot has under other signatures.

type unsafeSlice struct {
	Data unsafe.Pointer
	Len  int
	Cap  int
}

// The iterator buffer ugorji allocates: gc's linknameIter and padding.
type mapIter struct {
	key   unsafe.Pointer
	value unsafe.Pointer
	_     [2]unsafe.Pointer
	_     uintptr
}

//go:linkname rtgrowslice runtime.growslice
func rtgrowslice(oldPtr unsafe.Pointer, newLen, oldCap, num int, typ unsafe.Pointer) unsafeSlice

//go:linkname makemap runtime.makemap
func makemap(typ unsafe.Pointer, size int, h unsafe.Pointer) unsafe.Pointer

//go:linkname mallocgc runtime.mallocgc
func mallocgc(size uintptr, typ unsafe.Pointer, needzero bool) unsafe.Pointer

//go:linkname mapiterinit runtime.mapiterinit
func mapiterinit(typ unsafe.Pointer, m unsafe.Pointer, it unsafe.Pointer)

//go:linkname mapiternext runtime.mapiternext
func mapiternext(it unsafe.Pointer) (key unsafe.Pointer)

//go:linkname mapassign_fast64ptr runtime.mapassign_fast64ptr
func mapassign_fast64ptr(typ unsafe.Pointer, m unsafe.Pointer, key unsafe.Pointer) unsafe.Pointer

//go:linkname typedmemclr reflect.typedmemclr
func typedmemclr(typ unsafe.Pointer, dst unsafe.Pointer)

type eface struct{ typ, data unsafe.Pointer }

func typeOf(x any) unsafe.Pointer { return (*eface)(unsafe.Pointer(&x)).typ }

type pair struct {
	s string
	p *int
}

func main() {
	// growslice: grow a []pair of length and capacity 2 by 3.
	n := 7
	old := []pair{{"a", &n}, {"b", nil}}
	et := typeOf(pair{})
	s := rtgrowslice(unsafe.Pointer(&old[0]), 5, 2, 3, et)
	grown := *(*[]pair)(unsafe.Pointer(&s))
	runtime.GC()
	fmt.Println(len(grown), cap(grown) >= 5, grown[0].s, *grown[0].p, grown[1].s, grown[4].s == "")

	// makemap and mapassign_fast64ptr: a map[*int]int built through the runtime.
	var proto map[*int]int
	mt := typeOf(proto)
	mp := makemap(mt, 4, nil)
	m := *(*map[*int]int)(unsafe.Pointer(&mp))
	keys := make([]*int, 20)
	for i := range keys {
		keys[i] = new(int)
		*keys[i] = i
		*(*int)(mapassign_fast64ptr(mt, mp, unsafe.Pointer(keys[i]))) = i * 10
	}
	sum := 0
	for _, k := range keys {
		sum += m[k]
	}
	fmt.Println(len(m), sum)

	// mapiterinit and mapiternext with ugorji's buffer, GC between steps.
	ms := map[string]int{}
	for i := range 30 {
		ms[fmt.Sprint("k", i)] = i
	}
	var it mapIter
	var seen []string
	total := 0
	for mapiterinit(typeOf(ms), *(*unsafe.Pointer)(unsafe.Pointer(&ms)), unsafe.Pointer(&it)); it.key != nil; mapiternext(unsafe.Pointer(&it)) {
		seen = append(seen, *(*string)(it.key))
		total += *(*int)(it.value)
		if len(seen)%7 == 0 {
			runtime.GC()
		}
	}
	sort.Strings(seen)
	fmt.Println(len(seen), total, seen[:3])

	// mallocgc and typedmemclr.
	pp := (*pair)(mallocgc(unsafe.Sizeof(pair{}), et, true))
	pp.s, pp.p = "x", &n
	typedmemclr(et, unsafe.Pointer(pp))
	fmt.Println(pp.s == "", pp.p == nil)

	// The pulled function is named as in gc (the traceback table drops
	// marmot's @gccompat suffix).
	f := rtgrowslice
	fmt.Println(runtime.FuncForPC(**(**uintptr)(unsafe.Pointer(&f))).Name())
}
