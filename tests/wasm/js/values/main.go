//go:build js

// values: the syscall/js Value API on plain JavaScript values: types,
// conversions, properties, arrays, constructors, byte copies, errors, and
// many short-lived values.
package main

import (
	"fmt"
	"runtime"
	"syscall/js"
)

// try runs f and prints what it panicked with, if anything.
func try(name string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("%s: panic: %v\n", name, r)
		}
	}()
	f()
	fmt.Println(name + ": no panic")
}

func main() {
	g := js.Global()
	fmt.Println("global", g.Type(), g.Truthy())
	math := g.Get("Math")
	fmt.Println("max", math.Call("max", 3, 7.5, -1).Float())
	fmt.Println("parseInt", g.Call("parseInt", "42").Int())
	fmt.Println("sqrt(-1)", math.Call("sqrt", -1).Float())
	fmt.Println("big", js.ValueOf(int64(1)<<53).Float(), js.ValueOf(uint32(1<<32-1)).Int())
	s := js.ValueOf("héllo, 世界")
	fmt.Println("string", s.String(), len(s.String()), s.Type())
	fmt.Println("nul", len(js.ValueOf("a\x00b").String()))
	fmt.Println("number as string", js.ValueOf(1.5).String(), js.ValueOf(true).String())
	fmt.Println("bool", js.ValueOf(true).Bool(), js.ValueOf(0).Truthy(), js.ValueOf("x").Truthy(), js.ValueOf("").Truthy())
	fmt.Println("null", js.Null().IsNull(), js.Null().Type(), js.Null().String())
	fmt.Println("undefined", js.Undefined().IsUndefined(), js.Undefined().Type(), js.Undefined().String())
	fmt.Println("symbol", g.Get("Symbol").Get("iterator").Type())
	fmt.Println("function", g.Get("parseInt").Type())

	obj := g.Get("Object").New()
	obj.Set("a", 1)
	obj.Set("b", "two")
	obj.Set("c", map[string]any{"d": []any{1, "x", nil, true, 2.5}})
	json := g.Get("JSON")
	fmt.Println("json", json.Call("stringify", obj).String())
	obj.Delete("a")
	fmt.Println("keys", g.Get("Object").Call("keys", obj).Call("join", ",").String())
	fmt.Println("nested", obj.Get("c").Get("d").Index(1).String(), obj.Get("missing").IsUndefined())

	arr := js.ValueOf([]any{10, 20, 30})
	arr.SetIndex(1, "twenty")
	arr.SetIndex(4, 50)
	fmt.Println("array", arr.Length(), arr.Index(1).String(), arr.Index(3).IsUndefined(), arr.Call("join", "|").String())
	fmt.Println("instanceof", arr.InstanceOf(g.Get("Array")), obj.InstanceOf(g.Get("Array")))
	fmt.Println("equal", g.Get("Math").Equal(math), js.ValueOf(1).Equal(js.ValueOf(1)), js.Null().Equal(js.Undefined()), obj.Equal(arr))
	fmt.Println("date", g.Get("Date").New(0).Call("toISOString").String())

	g.Set("fromGo", 21)
	fmt.Println("eval", g.Call("eval", "fromGo * 2").Int())
	g.Delete("fromGo")
	fmt.Println("deleted", g.Get("fromGo").IsUndefined())

	u := g.Get("Uint8Array").New(4)
	fmt.Println("copy to js", js.CopyBytesToJS(u, []byte{1, 2, 3, 4, 5}), u.Call("join", ",").String())
	b := make([]byte, 8)
	fmt.Println("copy to go", js.CopyBytesToGo(b, u), b)
	big := make([]byte, 1<<20)
	for i := range big {
		big[i] = byte(i * 7)
	}
	ub := g.Get("Uint8Array").New(len(big))
	js.CopyBytesToJS(ub, big)
	sum := 0
	for _, c := range []int{0, 1, 4095, 1<<20 - 1} {
		sum += ub.Index(c).Int()
	}
	fmt.Println("copy 1 MiB", ub.Length(), sum)

	try("JSON.parse", func() { json.Call("parse", "{bad") })
	try("throw string", func() { g.Call("eval", "(() => { throw 'plain' })()") })
	try("Get on number", func() { js.ValueOf(1).Get("x") })
	try("Int on string", func() { js.ValueOf("s").Int() })
	try("call of a non-function", func() { obj.Call("b") })
	try("ValueOf struct", func() { js.ValueOf(struct{}{}) })
	try("CopyBytesToGo from an array", func() { js.CopyBytesToGo(b, arr) })
	try("Length of undefined", func() { js.Undefined().Length() })

	// Many short-lived values: the handle table must not keep them all.
	for i := range 300000 {
		v := js.ValueOf(fmt.Sprint(i))
		if i%100000 == 0 {
			fmt.Println("value", v.String())
		}
		_ = g.Get("Math")
		if i%50000 == 0 {
			runtime.GC()
		}
	}
	fmt.Println("many values done")
}
