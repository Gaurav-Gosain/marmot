package runtime

import (
	"sync"
	"testing"
)

type homeCall struct {
	key       uint64
	line, off uint32
}

// Three calls that share a cache entry. With a sum of the two words in place of a version, a reader
// that took one word of each accepted the second call's offset for the first call.
var homeCalls = []homeCall{
	{1 << 32, 42, 9},
	{9 << 32, 42, 4705513},
	{55199<<32 | 2888, 496784, 1},
}

func checkHome(t *testing.T, tab *pclnTable, c homeCall, when string) (hit bool) {
	off, ok := tab.homeCached(c.key, c.line)
	if ok && off != c.off {
		t.Errorf("%s: the cache gives offset %d for key %#x line %d, want %d or a miss", when, off, c.key, c.line, c.off)
	}
	return ok
}

// TestHomeEntryInterleaved replaces the entry at each point of a read, once or twice, and reads and
// writes it at each point of a write.
func TestHomeEntryInterleaved(t *testing.T) {
	defer func() { afterLoad, afterWrite = nil, nil }()
	a, b, c := homeCalls[0], homeCalls[1], homeCalls[2]
	var probe pclnTable
	if s := probe.homeSlot(a.key, a.line); s != probe.homeSlot(b.key, b.line) || s != probe.homeSlot(c.key, c.line) {
		t.Fatal("the calls do not share an entry: the test checks nothing")
	}
	store := func(tab *pclnTable, c homeCall) { tab.homeStore(c.key, c.line, c.off) }

	for first := 1; first <= 4; first++ {
		for second := first; second <= 5; second++ { // 5: past the last load, one replacement
			var tab pclnTable
			store(&tab, a)
			if !checkHome(t, &tab, a, "at rest") {
				t.Fatal("a stored call is a miss")
			}
			n := 0
			var hook func()
			hook = func() {
				n++
				afterLoad = nil
				if n == first {
					store(&tab, b)
				}
				if n == second {
					store(&tab, c)
				}
				afterLoad = hook
			}
			afterLoad = hook
			checkHome(t, &tab, a, "replaced during a read")
			afterLoad = nil
		}
	}

	var tab pclnTable
	store(&tab, a)
	points := 0
	var hook func()
	hook = func() {
		points++
		afterWrite = nil
		for _, x := range homeCalls {
			checkHome(t, &tab, x, "during a write")
		}
		store(&tab, b) // gives up, or is a whole write
		for _, x := range homeCalls {
			checkHome(t, &tab, x, "after a write during a write")
		}
		afterWrite = hook
	}
	afterWrite = hook
	store(&tab, c)
	afterWrite = nil
	if points < 3 {
		t.Errorf("a write has %d steps: the test checks nothing", points)
	}
	for _, x := range homeCalls {
		checkHome(t, &tab, x, "after the writes")
	}
}

// TestHomeEntryStress has goroutines read and replace one entry at the same time.
func TestHomeEntryStress(t *testing.T) {
	const rounds = 200000
	var tab pclnTable
	var wg sync.WaitGroup
	hits := make([]int, 4)
	for g := range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := range rounds {
				c := homeCalls[(i+g)%len(homeCalls)]
				tab.homeStore(c.key, c.line, c.off)
			}
		}()
		go func() {
			defer wg.Done()
			for i := range rounds {
				if checkHome(t, &tab, homeCalls[(i+g)%len(homeCalls)], "under load") {
					hits[g]++
				}
			}
		}()
	}
	wg.Wait()
	if hits[0]+hits[1]+hits[2]+hits[3] == 0 {
		t.Error("no read hit the entry: the test checks nothing")
	}
}
