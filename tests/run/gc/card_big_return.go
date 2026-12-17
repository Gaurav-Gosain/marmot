// A big value (over 256 bytes) returned by a function is copied to a new
// heap object (escapeBig). Its pointer is read from a heap slot, the slot is
// then overwritten, and the copy is held while a concurrent mark runs. An
// object allocated during the mark is marked and not scanned again unless
// its card is dirty, so the copy needs the cards of its pointer words. Meant
// for conform -modes cards (MARMOT_WB=cards, MARMOT_GC_CONC=1,
// MARMOT_GC_VERIFY=1), and for verify/check -cards, which rejects the copy
// without its cards.
package main

import (
	"fmt"
	"sync"
)

type node struct {
	v   int
	pad [6]int
}

type big struct {
	p   *node
	pad [40]int
}

const nslots = 1 << 16

// A heap array, not a global: reached only while the mark runs beside the
// program.
var slots []*node

//go:noinline
func take(i int) big {
	var b big
	b.p = slots[i]
	b.pad[0] = i
	return b
}

func worker(w int, bad *int, wg *sync.WaitGroup) {
	defer wg.Done()
	keep := make([]*big, 1<<10)
	x := uint32(12345 + w*7919)
	for round := 0; round < 40; round++ {
		for k := range keep {
			x ^= x << 13
			x ^= x >> 17
			x ^= x << 5
			i := int(x%(nslots/4))*4 + w // each worker owns a quarter
			b := take(i)
			slots[i] = &node{v: b.p.v}
			keep[k] = &b
		}
		for _, b := range keep {
			if b.p.v != b.pad[0] {
				*bad++
			}
		}
	}
}

func main() {
	slots = make([]*node, nslots)
	for i := range slots {
		slots[i] = &node{v: i}
	}
	var wg sync.WaitGroup
	bad := make([]int, 4)
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go worker(w, &bad[w], &wg)
	}
	wg.Wait()
	fmt.Println("bad", bad[0]+bad[1]+bad[2]+bad[3])
}
