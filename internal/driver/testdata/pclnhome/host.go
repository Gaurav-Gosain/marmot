// Package runtime is lib/src/runtime/pcln.go, copied here by TestPclnHomePC, and what it takes from
// the rest of the runtime.
package runtime

import "sync/atomic"

const maxInlineDepth = 32

// afterLoad and afterWrite run after each atomic operation, for tests that interleave two users of
// the cache by hand.
var afterLoad, afterWrite func()

func atomicLoad64(p *uint64) uint64 {
	v := atomic.LoadUint64(p)
	if afterLoad != nil {
		afterLoad()
	}
	return v
}

func atomicStore64(p *uint64, v uint64) {
	atomic.StoreUint64(p, v)
	if afterWrite != nil {
		afterWrite()
	}
}

func atomicCas64(p *uint64, old, new uint64) bool {
	ok := atomic.CompareAndSwapUint64(p, old, new)
	if afterWrite != nil {
		afterWrite()
	}
	return ok
}
