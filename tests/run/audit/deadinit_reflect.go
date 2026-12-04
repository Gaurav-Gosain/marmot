// A map read only by a method that main reaches through reflect.
package main

import "reflect"

var tab = map[string]int{"a": 4}

type T struct{}

func (T) Get() int { return tab["a"] }

func main() {
	m := reflect.ValueOf(T{}).MethodByName("Get")
	println(m.Call(nil)[0].Int())
}
