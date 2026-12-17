// Command bigsize asks for allocations just over 4 GiB on wasip1/wasm, where
// linear memory holds at most 4 GiB. Each must panic as in gc (or, for a map
// hint, be ignored) and must not hand back a smaller object.
package main

import (
	"fmt"
	"os"
	"reflect"
	"strings"
)

// big is a variable so that no size is a constant.
var big = 1<<32 + 16

func try(name string, f func() int) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("%s: panic: %v\n", name, r)
		}
	}()
	fmt.Printf("%s: no panic, %d\n", name, f())
}

func main() {
	try("make []byte", func() int { return len(make([]byte, big)) })
	try("make []int64", func() int { return len(make([]int64, big/8+2)) })
	try("append", func() int {
		s := make([]byte, 1)
		return len(append(s, make([]byte, big)...))
	})
	try("make chan", func() int { return cap(make(chan byte, big)) })
	try("reflect.MakeSlice", func() int {
		return reflect.MakeSlice(reflect.TypeOf([]byte(nil)), big, big).Len()
	})
	try("strings.Repeat", func() int { return len(strings.Repeat("ab", big/2+8)) })
	try("make map", func() int {
		m := make(map[int]int, big/16+1)
		for i := range 1000 {
			m[i] = i
		}
		return len(m)
	})
	fmt.Println("bigsize: done")
	os.Exit(0)
}
