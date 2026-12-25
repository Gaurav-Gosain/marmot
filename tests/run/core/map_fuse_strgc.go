// m[k] += s on strings: the concatenation allocates between the slot lookup and the store, so
// a collection can run while only the slot pointer holds the map's memory (the map itself is
// dead after the statement). Goroutines meanwhile allocate and check buffers of many sizes:
// memory freed from under the slot and given to them would be overwritten by the store.
// Run under gcstress and poison.
package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
)

var sink int

//go:noinline
func deadMap(n int, s string) {
	m := make(map[int]string)
	for i := 0; i < n; i++ {
		m[i] = "v"
	}
	m[n/2] += s // m is dead after this statement
}

//go:noinline
func liveMap(n int, s string) map[int]string {
	m := make(map[int]string)
	for i := 0; i < n; i++ {
		m[i] = "v"
	}
	m[n/2] += s
	m[n/2] += s
	return m
}

func checker(id int, stop <-chan struct{}, bad *int, mu *sync.Mutex, wg *sync.WaitGroup) {
	defer wg.Done()
	var keep [][]byte
	for r := 0; r < 4000; r++ { // bounded: gcstress collects at every slow-path allocation
		select {
		case <-stop:
			return
		default:
		}
		sz := 16 << (r % 8) // 16 .. 2048 bytes
		b := make([]byte, sz)
		for i := range b {
			b[i] = byte(id + i)
		}
		keep = append(keep, b)
		if len(keep) > 64 {
			for _, k := range keep {
				for i := range k {
					if k[i] != byte(id+i) {
						mu.Lock()
						*bad++
						mu.Unlock()
						break
					}
				}
			}
			keep = keep[:0]
		}
	}
}

func main() {
	stop := make(chan struct{})
	var mu sync.Mutex
	var wg sync.WaitGroup
	bad := 0
	for id := 0; id < 3; id++ {
		wg.Add(1)
		go checker(id, stop, &bad, &mu, &wg)
	}
	s := strings.Repeat("x", 40)
	for r := 0; r < 300; r++ {
		deadMap(1+r%40, s)
		if r%50 == 0 {
			runtime.GC()
		}
	}
	got := ""
	for r := 0; r < 100; r++ {
		m := liveMap(1+r%40, s)
		got = m[(1+r%40)/2]
		sink += len(m)
	}
	close(stop)
	wg.Wait()
	fmt.Println("live value", len(got), got == "v"+s+s)
	fmt.Println("corrupt buffers", bad)
}
