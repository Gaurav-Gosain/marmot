// Command condbarrier meets blocks of goroutines at a sync.Mutex and
// sync.Cond barrier, as a GPU kernel emulation does with one goroutine per
// thread. Under -race, 8 blocks of 256 goroutines once ended in "all
// goroutines are asleep" and 256 blocks of 64 in "sync: unlock of unlocked
// mutex": a compare-and-swap in sync.Mutex that failed counted as done.
package main

import (
	"fmt"
	"sync"
)

type barrier struct {
	mu      sync.Mutex
	cond    sync.Cond
	n, here int
	gen     uint64
}

func newBarrier(n int) *barrier {
	b := &barrier{n: n}
	b.cond.L = &b.mu
	return b
}

func (b *barrier) wait() {
	b.mu.Lock()
	gen := b.gen
	b.here++
	if b.here == b.n {
		b.here = 0
		b.gen++
		b.cond.Broadcast()
		b.mu.Unlock()
		return
	}
	for gen == b.gen {
		b.cond.Wait()
	}
	b.mu.Unlock()
}

// run sums 0..threads-1 in each block by a tree reduction with a barrier
// after each step.
func run(blocks, threads int) bool {
	var wg sync.WaitGroup
	sums := make([]int, blocks)
	for k := range blocks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := newBarrier(threads)
			part := make([]int, threads)
			var tw sync.WaitGroup
			for j := range threads {
				tw.Add(1)
				go func() {
					defer tw.Done()
					part[j] = j
					b.wait()
					for s := threads / 2; s > 0; s /= 2 {
						if j < s {
							part[j] += part[j+s]
						}
						b.wait()
					}
				}()
			}
			tw.Wait()
			sums[k] = part[0]
		}()
	}
	wg.Wait()
	for _, s := range sums {
		if s != threads*(threads-1)/2 {
			return false
		}
	}
	return true
}

func main() {
	for _, c := range [][2]int{{8, 256}, {256, 64}, {64, 256}} {
		fmt.Println(c[0], "blocks of", c[1], "threads:", run(c[0], c[1]))
	}
}
