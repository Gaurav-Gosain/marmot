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
	if cacheChaos == "" {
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
