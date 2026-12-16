// Pointers moved by runtime copies while a concurrent mark runs: each worker
// moves pointers out of heap slots with one kind of copy and then
// overwrites the slot, so the copy holds the only reference. A copy the
// compiler or the runtime makes with memmove stores pointers without a
// card: a destination the mark has scanned, or one allocated during the
// mark, is not scanned again and the moved objects are left unmarked. Meant
// for conform -modes cards (MARMOT_WB=cards, MARMOT_GC_CONC=1,
// MARMOT_GC_VERIFY=1): gc verify then reports reachable objects left
// unmarked. Kinds: channel buffer (typedmemmove), copy (slicecopy), append
// in place and append to a new array (memmove), map growth (typedmemmove),
// an array value moved to the heap.
package main

import (
	"fmt"
	"sync"
)

type node struct {
	v   int
	pad [6]int
}

const (
	nslots = 1 << 20
	nkeep  = 1 << 11
	rounds = 60
	kinds  = 6
)

// A heap array: reached only while the mark runs beside the program.
var slots []*node

type rng uint32

func (x *rng) next() int {
	*x ^= *x << 13
	*x ^= *x >> 17
	*x ^= *x << 5
	return int(*x)
}

// take returns the node in a slot this worker owns and puts a new one in.
//
//go:noinline
func take(w int, x *rng) (*node, int) {
	i := (x.next()%(nslots/kinds))*kinds + w
	p := slots[i]
	slots[i] = &node{v: p.v}
	return p, p.v
}

type arr8 [8]*node

//go:noinline
func boxArr(a arr8) *arr8 { return &a }

func worker(w int, bad *int, wg *sync.WaitGroup) {
	defer wg.Done()
	x := rng(12345 + w*7919)
	want := make([]int, nkeep)
	check := func(i int, p *node) {
		if p.v != want[i] {
			*bad++
		}
	}
	keep := make([]*node, nkeep)
	for r := 0; r < rounds; r++ {
		switch w {
		case 0: // channel buffer
			ch := make(chan *node, nkeep)
			for k := 0; k < nkeep; k++ {
				p, v := take(w, &x)
				want[k] = v
				ch <- p
			}
			for k := 0; k < nkeep; k++ {
				check(k, <-ch)
			}
		case 1: // copy into a scanned array
			for k := 0; k < nkeep; k++ {
				i := (x.next()%(nslots/kinds))*kinds + w
				want[k] = slots[i].v
				copy(keep[k:k+1], slots[i:i+1])
				slots[i] = &node{v: want[k]}
			}
			for k, p := range keep {
				check(k, p)
			}
		case 2: // append in place
			keep = keep[:0]
			for k := 0; k < nkeep; k++ {
				i := (x.next()%(nslots/kinds))*kinds + w
				want[k] = slots[i].v
				keep = append(keep, slots[i:i+1]...)
				slots[i] = &node{v: want[k]}
			}
			for k, p := range keep {
				check(k, p)
			}
		case 3: // append to a new array
			var parts [][]*node
			for k := 0; k < nkeep; k++ {
				i := (x.next()%(nslots/kinds))*kinds + w
				want[k] = slots[i].v
				parts = append(parts, append([]*node(nil), slots[i:i+1]...))
				slots[i] = &node{v: want[k]}
			}
			for k, s := range parts {
				check(k, s[0])
			}
		case 4: // map growth
			m := make(map[int]*node)
			for k := 0; k < nkeep; k++ {
				p, v := take(w, &x)
				want[k] = v
				m[k] = p
			}
			for k := 0; k < nkeep; k++ {
				check(k, m[k])
			}
		case 5: // array value moved to the heap
			var boxes []*arr8
			for k := 0; k < nkeep; k += 8 {
				var a arr8
				for j := range a {
					p, v := take(w, &x)
					want[k+j] = v
					a[j] = p
				}
				boxes = append(boxes, boxArr(a))
			}
			for k := 0; k < nkeep; k++ {
				check(k, boxes[k/8][k%8])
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
	bad := make([]int, kinds)
	for w := 0; w < kinds; w++ {
		wg.Add(1)
		go worker(w, &bad[w], &wg)
	}
	wg.Wait()
	fmt.Println("bad", bad)
}
