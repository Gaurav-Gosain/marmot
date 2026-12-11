package main

// runtime.MemStats.HeapInuse is the bytes of spans that hold objects, as
// gc's, not the bytes of the objects. When one object in eight survives a
// collection every span stays, so HeapInuse keeps most of the bytes once
// allocated while HeapAlloc drops to the survivors. A HeapInuse that read
// HeapAlloc hid that slack.

import (
	"fmt"
	"runtime"
)

type obj struct{ a [6]uint64 } // 48 bytes

var keep []*obj

// fill allocates the objects and keeps one in eight. The slice of all of
// them lives in its frame only, which is gone when main collects (a dead
// slot of main's frame could still hold it in a dev build).
//
//go:noinline
func fill() {
	const n = 1 << 17 // 6 MiB of 48-byte objects
	all := make([]*obj, n)
	for i := range all {
		all[i] = new(obj)
	}
	for i := 0; i < n; i += 8 {
		keep = append(keep, all[i])
	}
}

func main() {
	fill()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	kept := uint64(len(keep)) * 48
	fmt.Println("in use holds the alloc:", m.HeapInuse >= m.HeapAlloc)
	fmt.Println("spans with one survivor in eight stay in use:", m.HeapInuse-m.HeapAlloc >= 2*kept)
	fmt.Println("idle is the rest of the heap:", m.HeapIdle+m.HeapInuse == m.HeapSys)
	runtime.KeepAlive(keep)
}
