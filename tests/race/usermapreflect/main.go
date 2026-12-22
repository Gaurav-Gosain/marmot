// Command usermapreflect stores into a map with reflect.Value.SetMapIndex while
// another goroutine reads it. SetMapIndex reaches the runtime
// (reflect_mapassign0).
// The race detector must report it, and the program exits 66, as with gc.
// It keeps runtime map operations of the program annotated: only the
// runtime's own tables skip the annotations (weakmake).
package main

import (
	"reflect"
	"sync"
)

func main() {
	m := map[int]int{1: 1}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		reflect.ValueOf(m).SetMapIndex(reflect.ValueOf(2), reflect.ValueOf(2))
	}()
	go func() {
		defer wg.Done()
		_ = m[1]
	}()
	wg.Wait()
}
