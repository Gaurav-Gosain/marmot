package main

import (
	"reflect"

	"github.com/Gaurav-Gosain/marmot/backend/test/driver/Inputs/oneowner/peer"
	"github.com/Gaurav-Gosain/marmot/backend/test/driver/Inputs/oneowner/source"
)

var function = source.Identity[int]

func main() {
	p := reflect.ValueOf(function).Pointer()
	if p == 0 || p != reflect.ValueOf(source.Function).Pointer() || p != reflect.ValueOf(peer.Function).Pointer() {
		panic("The function addresses differ.")
	}
	a, b := source.Method(function(17)), peer.Method(peer.Function(29))
	if a() != 17 || b() != 29 || a() != 17 {
		panic("A method value lost its receiver.")
	}
	if peer.Unbox(source.Box[int]{Value: source.Function(23)}) != 23 ||
		peer.Unbox(source.Box[string]{Value: "four"}) != 4 || peer.Unbox(source.Box[byte]{}) != -1 {
		panic("The type switch selected the wrong case.")
	}
}
