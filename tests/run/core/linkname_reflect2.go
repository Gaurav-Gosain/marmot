package main

import (
	"fmt"
	"reflect"
	"runtime"
	"sort"
	"unsafe"
)

// The declarations are modern-go/reflect2 v1.0.2's (unsafe_link.go, go_above_118.go).

type eface struct{ rtype, data unsafe.Pointer }

func rtypeOf(x any) unsafe.Pointer { return (*eface)(unsafe.Pointer(&x)).rtype }

// hiter is the pre-Go 1.24 runtime iterator that reflect2 allocates.
type hiter struct {
	key, value, t, h, buckets, bptr unsafe.Pointer
	overflow, oldoverflow           *[]unsafe.Pointer
	startBucket                     uintptr
	offset                          uint8
	wrapped                         bool
	B, i                            uint8
	bucket, checkBucket             uintptr
}

type sliceHeader struct {
	data     unsafe.Pointer
	len, cap int
}

//go:linkname mapiterinit reflect.mapiterinit
func mapiterinit(rtype, m unsafe.Pointer, it *hiter)

//go:linkname mapiternext reflect.mapiternext
func mapiternext(it *hiter)

//go:linkname mapassign reflect.mapassign
func mapassign(rtype, m, key, val unsafe.Pointer)

//go:linkname mapaccess reflect.mapaccess
func mapaccess(rtype, m, key unsafe.Pointer) unsafe.Pointer

//go:linkname maplen reflect.maplen
func maplen(m unsafe.Pointer) int

//go:linkname unsafe_New reflect.unsafe_New
func unsafe_New(rtype unsafe.Pointer) unsafe.Pointer

//go:linkname unsafe_NewArray reflect.unsafe_NewArray
func unsafe_NewArray(rtype unsafe.Pointer, n int) unsafe.Pointer

//go:linkname typedmemmove reflect.typedmemmove
func typedmemmove(rtype, dst, src unsafe.Pointer)

//go:linkname typedslicecopy reflect.typedslicecopy
func typedslicecopy(elemType unsafe.Pointer, dst, src sliceHeader) int

//go:linkname ifaceE2I reflect.ifaceE2I
func ifaceE2I(rtype unsafe.Pointer, src any, dst unsafe.Pointer)

//go:linkname makemap reflect.makemap
func makemap(rtype unsafe.Pointer, cap int) (m unsafe.Pointer)

//go:linkname typelinks2 reflect.typelinks
func typelinks2() (sections []unsafe.Pointer, offset [][]int32)

//go:linkname resolveTypeOff reflect.resolveTypeOff
func resolveTypeOff(rtype unsafe.Pointer, off int32) unsafe.Pointer

type named struct {
	s string
	p *int
}

func (n named) String() string { return n.s }

func mapPtr(m *map[string]int) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(m)) }

func main() {
	m := map[string]int{}
	mt, mp := rtypeOf(m), mapPtr(&m)
	for i := range 40 {
		k, v := fmt.Sprint("k", i), i*i
		mapassign(mt, mp, unsafe.Pointer(&k), unsafe.Pointer(&v))
	}
	k := "k7"
	fmt.Println(len(m), maplen(mp), *(*int)(mapaccess(mt, mp, unsafe.Pointer(&k))), m["k39"])
	k = "none"
	fmt.Println(mapaccess(mt, mp, unsafe.Pointer(&k)) == nil)

	it := new(hiter)
	var keys []string
	sum := 0
	for mapiterinit(mt, mp, it); it.key != nil; mapiternext(it) {
		keys = append(keys, *(*string)(it.key))
		sum += *(*int)(it.value)
		if len(keys)%10 == 0 {
			runtime.GC() // the iterator lives in reflect2's hiter, which the collector scans
		}
	}
	sort.Strings(keys)
	fmt.Println(len(keys), sum, keys[:3], it.t != nil)

	var nilMap map[string]int
	it = new(hiter)
	mapiterinit(mt, mapPtr(&nilMap), it)
	fmt.Println(it.key == nil, maplen(mapPtr(&nilMap)))

	x := 5
	nt := rtypeOf(named{})
	p := (*named)(unsafe_New(nt))
	src := named{"hello", &x}
	typedmemmove(nt, unsafe.Pointer(p), unsafe.Pointer(&src))
	runtime.GC()
	fmt.Println(p.s, *p.p)

	dst := (*[3]named)(unsafe_NewArray(nt, 3))[:]
	from := []named{{"a", &x}, {"b", nil}}
	n := typedslicecopy(nt, *(*sliceHeader)(unsafe.Pointer(&dst)), *(*sliceHeader)(unsafe.Pointer(&from)))
	fmt.Println(n, dst[0].s, dst[1].s, dst[2].s == "", *dst[0].p)

	var st fmt.Stringer
	var it2 any = reflect.TypeOf((*fmt.Stringer)(nil)).Elem()
	ifaceE2I((*eface)(unsafe.Pointer(&it2)).data, named{"via ifaceE2I", nil}, unsafe.Pointer(&st))
	fmt.Println(st.String())

	// makemap: reflect2's MakeMap.
	mm := makemap(rtypeOf(map[int]string(nil)), 4)
	made := *(*map[int]string)(unsafe.Pointer(&mm))
	made[1], made[2] = "one", "two"
	fmt.Println(len(made), made[2])

	// typelinks and resolveTypeOff: reflect2's type-by-name map finds an
	// unnamed composite type.
	want := rtypeOf([]*named(nil))
	found := false
	sections, offs := typelinks2()
	for i, base := range sections {
		for _, off := range offs[i] {
			if resolveTypeOff(base, off) == want {
				found = true
			}
		}
	}
	fmt.Println("typelinks has []*named:", found)
}
