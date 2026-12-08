// reflect.Value.SetIterKey and SetIterValue read the entry in place and
// allocate nothing, as in gc (marmot's reflect called v.Set(iter.Key()),
// which boxed a copy of every key and value). The value set must still be a
// copy: changing the map afterwards must not change it. Unexported maps, unassignable targets and calls before Next or
// after the last entry panic as in gc.
package main

import (
	"fmt"
	"reflect"
	"runtime"
	"sort"
)

type key struct {
	a, b int64
	s    string
}

type val struct {
	p *int
	n [4]int32
}

type holder struct {
	m map[string]int
}

// try runs f. With msg, a panic prints its message (the messages that
// marmot's reflect words as gc does).
func try(name string, msg bool, f func()) {
	defer func() {
		if r := recover(); r != nil {
			if msg {
				fmt.Println(name, "panics:", r)
			} else {
				fmt.Println(name, "panics")
			}
		}
	}()
	f()
	fmt.Println(name, "ok")
}

func main() {
	x := 7
	m := map[key]val{}
	for i := 0; i < 50; i++ {
		m[key{int64(i), int64(-i), fmt.Sprint("k", i)}] = val{&x, [4]int32{int32(i), 1, 2, 3}}
	}
	mv := reflect.ValueOf(m)
	k := reflect.New(mv.Type().Key()).Elem()
	v := reflect.New(mv.Type().Elem()).Elem()
	var lines []string
	for it := mv.MapRange(); it.Next(); {
		k.SetIterKey(it)
		v.SetIterValue(it)
		kk := k.Interface().(key)
		vv := v.Interface().(val)
		lines = append(lines, fmt.Sprint(kk.a, kk.b, kk.s, *vv.p, vv.n))
	}
	sort.Strings(lines)
	fmt.Println(len(lines), lines[0], lines[len(lines)-1])

	// No allocation per entry.
	it := mv.MapRange()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	before := ms.Mallocs
	n := 0
	for it.Next() {
		k.SetIterKey(it)
		v.SetIterValue(it)
		n++
	}
	runtime.ReadMemStats(&ms)
	fmt.Println("entries", n, "allocations per entry below one:", float64(ms.Mallocs-before)/float64(n) < 1)

	// Into an interface. Known difference from gc: gc's SetIterKey leaves
	// such an interface pointing into the map's memory, so a later map change
	// shows through it. marmot copies the entry. The test prints the values
	// before the map changes, where both agree.
	small := map[string][3]int{"a": {1, 2, 3}}
	sv := reflect.ValueOf(small)
	var anyKey, anyVal any
	ak := reflect.ValueOf(&anyKey).Elem()
	av := reflect.ValueOf(&anyVal).Elem()
	arr := reflect.New(sv.Type().Elem()).Elem()
	str := reflect.New(sv.Type().Key()).Elem()
	for it := sv.MapRange(); it.Next(); {
		ak.SetIterKey(it)
		av.SetIterValue(it)
		arr.SetIterValue(it)
		str.SetIterKey(it)
	}
	fmt.Println("interfaces", anyKey, anyVal)

	// The value set is a copy: a later change to the map does not show.
	small["a"] = [3]int{9, 9, 9}
	delete(small, "a")
	for i := 0; i < 100; i++ {
		small[fmt.Sprint(i)] = [3]int{i, i, i}
	}
	runtime.GC()
	fmt.Println("copies", str.Interface(), arr.Interface())

	// Into an interface with methods.
	type stringer interface{ String() string }
	sm := map[reflect.Kind]int{reflect.Int: 1}
	var st stringer
	sk := reflect.ValueOf(&st).Elem()
	for it := reflect.ValueOf(sm).MapRange(); it.Next(); {
		sk.SetIterKey(it)
	}
	fmt.Println("stringer", st.String())

	try("unexported map", false, func() {
		h := holder{map[string]int{"a": 1}}
		f := reflect.ValueOf(h).Field(0)
		dst := reflect.New(reflect.TypeOf("")).Elem()
		it := f.MapRange()
		it.Next()
		dst.SetIterKey(it)
	})
	try("unassignable", false, func() {
		it := reflect.ValueOf(map[string]int{"a": 1}).MapRange()
		it.Next()
		reflect.ValueOf("x").SetIterKey(it)
	})
	try("wrong type", true, func() {
		it := reflect.ValueOf(map[string]int{"a": 1}).MapRange()
		it.Next()
		reflect.New(reflect.TypeOf(0)).Elem().SetIterKey(it)
	})
	try("before Next", true, func() {
		it := reflect.ValueOf(map[string]int{"a": 1}).MapRange()
		reflect.New(reflect.TypeOf("")).Elem().SetIterKey(it)
	})
	try("after the last entry", true, func() {
		it := reflect.ValueOf(map[string]int{"a": 1}).MapRange()
		for it.Next() {
		}
		reflect.New(reflect.TypeOf(0)).Elem().SetIterValue(it)
	})
}
