package main

import (
	"fmt"
	"math/rand"
	v2 "math/rand/v2"
	"reflect"
)

// Types made at run time are the types of the program: the index over the
// type strings finds each, whatever the length of the string.

type a struct{ X int }
type abcdefgh struct{ X int }
type abcdefghijklmnopqrstuvwxyz struct{ X int }

func same(name string, got, want reflect.Type) {
	fmt.Println(name, got == want, got)
}

func main() {
	same("array", reflect.ArrayOf(3, reflect.TypeFor[a]()), reflect.TypeFor[[3]a]())
	same("array8", reflect.ArrayOf(3, reflect.TypeFor[abcdefgh]()), reflect.TypeFor[[3]abcdefgh]())
	same("array26", reflect.ArrayOf(12, reflect.TypeFor[abcdefghijklmnopqrstuvwxyz]()), reflect.TypeFor[[12]abcdefghijklmnopqrstuvwxyz]())
	same("int", reflect.ArrayOf(1, reflect.TypeFor[int]()), reflect.TypeFor[[1]int]())
	same("slice", reflect.SliceOf(reflect.TypeFor[int8]()), reflect.TypeFor[[]int8]())
	same("slice2", reflect.SliceOf(reflect.TypeFor[[]a]()), reflect.TypeFor[[][]a]())
	same("map", reflect.MapOf(reflect.TypeFor[string](), reflect.TypeFor[abcdefgh]()), reflect.TypeFor[map[string]abcdefgh]())
	same("map2", reflect.MapOf(reflect.TypeFor[int](), reflect.TypeFor[int]()), reflect.TypeFor[map[int]int]())
	same("chan", reflect.ChanOf(reflect.BothDir, reflect.TypeFor[a]()), reflect.TypeFor[chan a]())
	same("func", reflect.FuncOf([]reflect.Type{reflect.TypeFor[int]()}, []reflect.Type{reflect.TypeFor[error]()}, false), reflect.TypeFor[func(int) error]())
	same("pointer", reflect.PointerTo(reflect.TypeFor[abcdefghijklmnopqrstuvwxyz]()), reflect.TypeFor[*abcdefghijklmnopqrstuvwxyz]())
	same("struct", reflect.StructOf([]reflect.StructField{{Name: "Y", Type: reflect.TypeFor[string]()}}), reflect.TypeFor[struct{ Y string }]())
	same("absent", reflect.ArrayOf(77, reflect.TypeFor[a]()), reflect.ArrayOf(77, reflect.TypeFor[a]()))

	// The packages share a name. Both slices have the same string and
	// hash, but the element descriptors distinguish them.
	a1, a2 := reflect.TypeFor[[]rand.Rand](), reflect.TypeFor[[]v2.Rand]()
	s1 := reflect.SliceOf(reflect.TypeFor[rand.Rand]())
	s2 := reflect.SliceOf(reflect.TypeFor[v2.Rand]())
	fmt.Println("identity", a1.String() == a2.String(), a1 != a2, s1 == a1, s2 == a2)
}
