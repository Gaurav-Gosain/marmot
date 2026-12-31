package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"runtime"
)

// The new capacity of a slice that reflect grows is zero, also for elements
// without pointers. The JSON decoder relies on it: a field that the text
// does not name must be zero in every element.

type win struct {
	Workspace int  `json:"workspace"`
	Scratch   bool `json:"scratch"`
}

type wide struct {
	A int     `json:"a"`
	B [6]int  `json:"b"`
	C float64 `json:"c"`
}

var sink [][]byte

// dirt leaves freed memory full of ones in the small size classes.
func dirt() {
	for i := range 400 {
		b := make([]byte, 16+i%240)
		for j := range b {
			b[j] = 0xff
		}
		sink = append(sink, b)
	}
	sink = nil
	runtime.GC()
}

func dirty(s []wide) int {
	n := 0
	for _, w := range s[:cap(s)] {
		if w != (wide{}) {
			n++
		}
	}
	return n
}

func main() {
	bad := 0
	for range 200 {
		dirt()
		var list struct{ Windows []win }
		if err := json.Unmarshal([]byte(`{"Windows":[{"workspace":1},{"workspace":2},{"workspace":3}]}`), &list); err != nil {
			panic(err)
		}
		for i, w := range list.Windows {
			if w.Workspace != i+1 || w.Scratch {
				bad++
			}
		}
		var ws []wide
		if err := json.Unmarshal([]byte(`[{},{},{},{},{}]`), &ws); err != nil {
			panic(err)
		}
		bad += dirty(ws)
		var s []wide
		v := reflect.ValueOf(&s).Elem()
		v.Grow(3)
		bad += dirty(s)
		v.SetLen(1)
		v.Grow(9)
		bad += dirty(s)
	}
	fmt.Println("bad", bad)

	s := make([]int, 2, 4)
	copy(s[:4], []int{1, 2, 3, 4})
	v := reflect.ValueOf(&s).Elem()
	v.Grow(10)
	fmt.Println(len(s), cap(s) >= 12, s[:4])
	t := reflect.Append(reflect.ValueOf([]int{5}), reflect.ValueOf(6), reflect.ValueOf(7)).Interface()
	fmt.Println(t)
	e := []struct{}{{}}
	ev := reflect.ValueOf(&e).Elem()
	ev.Grow(5)
	fmt.Println(len(e))
}
