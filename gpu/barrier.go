package gpu

import (
	"runtime"
	"sync"
)

// barrier is a reusable barrier for the n threads of one block on the CPU
// device.
type barrier struct {
	mu      sync.Mutex
	cond    sync.Cond
	n, here int
	gen     uint64
	broken  bool  // a thread panicked: the others stop at their next wait
	shared  []any // the block's shared variables, by number (Shared)
}

func newBarrier(n int) *barrier {
	b := &barrier{n: n}
	b.cond.L = &b.mu
	return b
}

func (b *barrier) wait() {
	b.mu.Lock()
	if b.broken {
		b.mu.Unlock()
		runtime.Goexit()
	}
	gen := b.gen
	b.here++
	if b.here == b.n {
		b.here = 0
		b.gen++
		b.cond.Broadcast()
		b.mu.Unlock()
		return
	}
	for gen == b.gen && !b.broken {
		b.cond.Wait()
	}
	broken := b.broken
	b.mu.Unlock()
	if broken {
		runtime.Goexit()
	}
}

// leave takes a thread that has returned out of the barrier: the others
// no longer wait for it.
func (b *barrier) leave() {
	b.mu.Lock()
	b.n--
	if b.here > 0 && b.here == b.n {
		b.here = 0
		b.gen++
		b.cond.Broadcast()
	}
	b.mu.Unlock()
}

// slot returns the block's shared variable k, made by mk on first use.
func (b *barrier) slot(k int, mk func() any) any {
	b.mu.Lock()
	defer b.mu.Unlock()
	for len(b.shared) <= k {
		b.shared = append(b.shared, nil)
	}
	if b.shared[k] == nil {
		b.shared[k] = mk()
	}
	return b.shared[k]
}

func (b *barrier) breakAll() {
	b.mu.Lock()
	b.broken = true
	b.cond.Broadcast()
	b.mu.Unlock()
}

// runBlock runs f for the n threads of a block, each on a goroutine, and
// returns when all have ended. When threads panic, it panics with the first
// value after the others have stopped.
func runBlock(n int, f func(j int, bar *barrier)) {
	bar := newBarrier(n)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		panicked bool
		value    any
	)
	wg.Add(n)
	for j := range n {
		go func() {
			defer wg.Done()
			defer bar.leave()
			defer func() {
				if r := recover(); r != nil {
					mu.Lock()
					if !panicked {
						panicked, value = true, r
					}
					mu.Unlock()
					bar.breakAll()
				}
			}()
			f(j, bar)
		}()
	}
	wg.Wait()
	if panicked {
		panic(value)
	}
}
