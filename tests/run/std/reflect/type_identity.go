// Reflect type identity of unnamed composite types: a type that reflect
// makes (SliceOf, MapOf, ...) is the same reflect.Type as the static one,
// and a value made with it asserts to the static type. On wasm this needs
// the type link table (marmot_tlinks) in the linked module.
package main

import (
	"fmt"
	"reflect"
)

type T struct{ A int }

func main() {
	it, st := reflect.TypeOf(0), reflect.TypeOf("")
	cases := []struct {
		name        string
		made, built reflect.Type
	}{
		{"SliceOf(int)", reflect.SliceOf(it), reflect.TypeOf([]int{})},
		{"PointerTo(T)", reflect.PointerTo(reflect.TypeOf(T{})), reflect.TypeOf(&T{})},
		{"PointerTo([]string)", reflect.PointerTo(reflect.TypeOf([]string{})), reflect.TypeOf(&[]string{})},
		{"MapOf(string,int)", reflect.MapOf(st, it), reflect.TypeOf(map[string]int{})},
		{"ArrayOf(4,int)", reflect.ArrayOf(4, it), reflect.TypeOf([4]int{})},
		{"ChanOf(both,int)", reflect.ChanOf(reflect.BothDir, it), reflect.TypeOf(make(chan int))},
		{"FuncOf(int)string", reflect.FuncOf([]reflect.Type{it}, []reflect.Type{st}, false), reflect.TypeOf(func(int) string { return "" })},
		{"SliceOf(*T)", reflect.SliceOf(reflect.TypeOf(&T{})), reflect.TypeOf([]*T{})},
	}
	keys := map[reflect.Type]string{}
	for _, c := range cases {
		keys[c.built] = c.name
		fmt.Printf("%-22s == %v, map key found %v\n", c.name, c.made == c.built, keys[c.made] == c.name)
	}
	// A value made through reflect asserts to the static type.
	v := reflect.MakeSlice(reflect.SliceOf(it), 2, 2).Interface()
	_, ok := v.([]int)
	fmt.Println("MakeSlice(SliceOf(int)).([]int):", ok)
	p := reflect.New(reflect.TypeOf(T{})).Interface()
	_, ok = p.(*T)
	fmt.Println("New(T).(*T):", ok)
	m := reflect.MakeMap(reflect.MapOf(st, it)).Interface()
	_, ok = m.(map[string]int)
	fmt.Println("MakeMap(MapOf(string,int)).(map[string]int):", ok)
}
