package main

import (
	"fmt"
	"runtime"
	"strconv"
	"time"
	"unique"
	"weak"
)

type holder struct {
	h unique.Handle[string]
	p *[64]byte
}

var got = make(chan holder, 64)

//go:noinline
func setup(n int) []weak.Pointer[[64]byte] {
	wps := make([]weak.Pointer[[64]byte], n)
	for i := 0; i < n; i++ {
		a := &holder{h: unique.Make("k" + strconv.Itoa(i)), p: new([64]byte)}
		a.p[0] = byte(i)
		wps[i] = weak.Make(a.p)
		runtime.SetFinalizer(a, func(a *holder) { got <- *a })
	}
	return wps
}

// Objects kept alive by a pending finalizer are still reachable: weak
// pointers to them stay valid, and unique handles stay canonical.
func main() {
	const n = 64
	wps := setup(n)
	runtime.GC()
	bad, seen, dl := 0, 0, time.After(3*time.Second)
loop:
	for seen < n {
		select {
		case a := <-got:
			seen++
			i := int(a.p[0])
			if wps[i].Value() != a.p {
				bad++
			}
			if unique.Make("k"+strconv.Itoa(i)) != a.h {
				bad++
			}
		case <-dl:
			break loop
		}
	}
	fmt.Println("finalizers ran:", seen > 0, "bad:", bad)
}
