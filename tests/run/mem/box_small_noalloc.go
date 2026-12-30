package main

import (
	"fmt"
	"runtime"
)

// A one-byte value, or a small integer, in an interface that escapes takes
// no memory: it points into a table of the runtime.

type color interface{ RGBA() uint32 }

type basic uint8

func (b basic) RGBA() uint32 { return uint32(b) }

type level int64

func (l level) RGBA() uint32 { return uint32(l) }

var (
	sink color
	any1 any
)

//go:noinline
func pick(i int) color {
	if i < 0 {
		return nil
	}
	return basic(uint8(i))
}

func mallocs(f func()) uint64 {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.Mallocs - a.Mallocs
}

func main() {
	var sum uint32
	n := mallocs(func() {
		for i := range 20000 {
			sink = pick(i & 15)
			sum += sink.RGBA()
			any1 = level(i & 255)
			sum += any1.(level).RGBA()
			any1 = i&1 == 0
		}
	})
	fmt.Println(sum, n < 1000)
}
