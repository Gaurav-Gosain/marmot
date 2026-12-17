// A store through a pointer to a small type that points into a large
// object. The compiler marks one card for all the stores into a small
// object until the next call, because the collector rescans a small object
// whole when one of its cards is dirty. It rescans a large object only on
// its dirty cards. Here pair is 248 bytes (stored as one value, not
// copied), q points into a large array of pairs, and for about half of the
// elements the fields a and b are on different cards. A pointer
// moved into q.b from a heap slot, then the slot overwritten, while a
// concurrent mark runs: the moved object must survive. Meant for conform
// -modes cards (MARMOT_WB=cards, MARMOT_GC_CONC=1, MARMOT_GC_VERIFY=1).
package main

import (
	"fmt"
	"sync"
)

type node struct {
	v   int
	pad [6]int
}

type pair struct {
	a   *node
	pad [29]int
	b   *node
}

const nslots = 1 << 20

// Heap arrays, not globals: the first stop of a cycle marks them but does
// not scan them.
var slots []*node

const npairs = 1 << 12

// set stores one pair value at q: its fields a and b may be on different
// cards.
//
//go:noinline
func set(q *pair, a, b *node) {
	*q = pair{a: a, b: b}
}

//go:noinline
func move(i int, q *pair, keep *node) {
	p := slots[i]
	set(q, keep, p)
	slots[i] = &node{v: p.v}
}

func worker(w int, bad *int, wg *sync.WaitGroup) {
	defer wg.Done()
	pairs := make([]pair, npairs) // 1 MB: a large object
	want := make([]int, npairs)
	keep := &node{v: -1}
	x := uint32(12345 + w*7919)
	for round := 0; round < 400; round++ {
		// Every 8th pair only: a store into a neighbour would mark the
		// card that holds b and hide the missing mark.
		for k := 0; k < npairs; k += 8 {
			x ^= x << 13
			x ^= x >> 17
			x ^= x << 5
			i := int(x%(nslots/4))*4 + w // each worker owns a quarter of the slots
			want[k] = slots[i].v
			move(i, &pairs[k], keep)
		}
		for k := 0; k < npairs; k += 8 {
			if pairs[k].b.v != want[k] || pairs[k].a != keep {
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
