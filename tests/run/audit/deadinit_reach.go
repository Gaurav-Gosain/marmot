// Dead initializer removal (MARMOT_DEADINIT) drops the initializer of a
// package variable that nothing reads. Each variable below is read only
// on a path that is easy to miss: a method reached by a type assertion, a
// generic method call, a closure set in init, an unsafe.Pointer taken in
// another initializer, a slice of an array, a pointer method of a type made
// with reflect.New, and a method value. Every initializer must run. The
// values come from a call at run time, so static data cannot hide a
// dropped initializer.
package main

import (
	"fmt"
	"reflect"
	"unsafe"
)

//go:noinline
func val(n int) int { return n }

var n1, n2, n3, n4, n5, n6 = val(1), val(2), val(3), val(4), val(5), val(6)

var t1 = map[string]int{"a": n1}

type U struct{}

func (U) Get() int { return t1["a"] }

var anyU any = U{}

var t2 = map[string]int{"a": n2}

type V struct{}

func (V) Get() int { return t2["a"] }

func call[T interface{ Get() int }](x T) int { return x.Get() }

var t3 = map[string]int{"a": n3}

var fv func() int

func init() { fv = func() int { return t3["a"] } }

var t4 = map[string]int{"a": n4}

var p4 = unsafe.Pointer(&t4)

var t5 = [3]int{n5, 6, 7}

var s5 = t5[:]

var t6 = map[string]int{"a": n6}

type W struct{ n int }

func (*W) Get() int { return t6["a"] }

var s7 = fmt.Sprint("seven")

var t7 = []string{s7}

type X struct{}

func (X) Name() string { return t7[0] }

func main() {
	fmt.Println(anyU.(interface{ Get() int }).Get())
	fmt.Println(call(V{}))
	fmt.Println(fv())
	fmt.Println((*(*map[string]int)(p4))["a"])
	fmt.Println(s5[0])
	w := reflect.New(reflect.TypeOf(W{})).Interface().(interface{ Get() int })
	fmt.Println(w.Get())
	f := X{}.Name
	fmt.Println(f())
}
