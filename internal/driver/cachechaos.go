package driver

import (
	"fmt"
	"os"
	"sync/atomic"

	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// cacheChaos, for TestCacheStress only: MARMOT_TEST_CACHE_CHAOS=1 removes
// or replaces each MLIR cache entry right after this build looked it up,
// as a concurrent build may (dropModule, a trim, a rewrite). A build must
// still succeed: it reads pins, not the entries. "nopin" does the same
// without pins, to show that the test catches the race.
var cacheChaos = os.Getenv("MARMOT_TEST_CACHE_CHAOS")

func init() {
	if cacheChaos == "" || cacheChaos == "trim" {
		return
	}
	var n atomic.Int64
	rootdir.PinHook = func(p string) {
		if n.Add(1)%2 == 0 {
			_ = os.Remove(p) // as dropModule did
			return
		}
		// As another build writing the entry again: a new file renamed over it.
		data, err := os.ReadFile(p)
		if err != nil {
			return
		}
		tmp := fmt.Sprintf("%s.chaos%d", p, os.Getpid())
		if os.WriteFile(tmp, data, 0o644) == nil {
			_ = os.Rename(tmp, p)
		}
	}
}

// chaosTrim, for TestCgoCacheTrim only: MARMOT_TEST_CACHE_CHAOS=trim runs
// a forced trim of the cache before and after the C side of the cgo
// packages is compiled, as a concurrent build's trim may run between this
// build's lookup of a cache entry and its use: the C compile reads cgo's
// generated files after the load looked them up, the backend reads the
// runtime bitcode and the link reads the objects later, all by path. A
// build must still succeed.
func (b *build) chaosTrim(stage string) {
	if cacheChaos != "trim" {
		return
	}
	before, after, err := rootdir.TrimCache(b.cfg.Root, true)
	b.logf("cache chaos: trim %d -> %d bytes (%v), %s", before, after, err, stage)
}
