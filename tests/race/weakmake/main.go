// Command weakmake makes weak pointers, unique handles and pins from many
// goroutines at once. The runtime keeps each of them in a Go map under a
// runtime lock (weakTable, unique's tables, pins). The race detector does not
// see runtime locks, so the map operations of the runtime must not be
// annotated as accesses of the program: on main 4b9128d1, weak.Make from two
// goroutines reported a data race on weakTable (crypto/ecdsa -race).
package main

import (
	"fmt"
	"runtime"
	"sync"
	"unique"
	"weak"
)

type obj struct{ n int }

func main() {
	const workers, rounds = 8, 2000
	var wg sync.WaitGroup
	var live [workers]int
	var keep [workers][]*obj
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < rounds; i++ {
				o := &obj{n: w*rounds + i}
				p := weak.Make(o)
				if p.Value() == o {
					live[w]++
				}
				if i%64 == 0 {
					keep[w] = append(keep[w], o)
				}
				h := unique.Make(fmt.Sprint("k", i%300))
				_ = h.Value()
				var pin runtime.Pinner
				pin.Pin(o)
				pin.Unpin()
			}
		}()
	}
	wg.Wait()
	n := 0
	for w := range live {
		n += live[w]
	}
	fmt.Println("weak pointers that held:", n == workers*rounds)
	for w := range keep {
		for _, o := range keep[w] {
			if weak.Make(o).Value() != o {
				fmt.Println("lost", o.n)
			}
		}
	}
	fmt.Println("ok")
}
