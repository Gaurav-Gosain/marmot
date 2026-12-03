// The block and mutex profiles, as gc's (mprof.go): runtime.SetBlockProfileRate,
// SetMutexProfileFraction, BlockProfile, MutexProfile and the records that
// runtime/pprof reads. Times are nanoseconds (pprof_cyclesPerSecond is 1e9).
//
// Block events: a goroutine that parks in a channel operation, a select, a
// sync.Mutex, RWMutex or WaitGroup semaphore or a sync.Cond wait notes when
// it first parked (blockMark); when the operation completes, blockDone
// records the time blocked, sampled as gc samples it. Mutex events: a
// sync.Mutex waiter notes when it parked (sudog.acquiretime), and the
// goroutine that unlocks and wakes it records the wait, at its own stack
// (Unlock), sampled one in rate. Stacks are return pcs from the first frame
// outside the runtime's internals (chanrecv1, chansend1 and selectgo stay,
// as in gc's profiles).
//
// Pure file.

package runtime

import "internal/profilerecord"

var (
	blockprofilerate uint64 // ns; 0: off, 1: every event
	mutexprofilerate uint64 // one in this many events; 0: off
	blockprofEver    uint32 // a rate was ever set: blockDone has work
)

// SetBlockProfileRate controls the fraction of goroutine blocking events
// that are reported in the blocking profile: on average one event per rate
// nanoseconds spent blocked. Rate 1 records every event, rate 0 or less
// turns the profile off.
func SetBlockProfileRate(rate int) {
	var r uint64
	if rate > 0 {
		r = uint64(rate)
		atomicStore32(&blockprofEver, 1)
	}
	atomicStore64(&blockprofilerate, r)
}

// SetMutexProfileFraction controls the fraction of mutex contention events
// that are reported in the mutex profile: on average 1/rate events. It
// returns the previous rate; rate 0 turns the profile off and a negative
// rate only reads the current one.
func SetMutexProfileFraction(rate int) int {
	if rate < 0 {
		return int(atomicLoad64(&mutexprofilerate))
	}
	old := atomicLoad64(&mutexprofilerate)
	atomicStore64(&mutexprofilerate, uint64(rate))
	if rate > 0 {
		atomicStore32(&blockprofEver, 1)
	}
	return int(old)
}

// blockMark notes, before gp parks, when its blocking operation began.
func blockMark(gp *g) {
	if gp.blockt0 == 0 && atomicLoad64(&blockprofilerate) != 0 {
		gp.blockt0 = rt_nanotime()
	}
}

// blockDone records the blocking operation of the calling goroutine that
// has just completed, if it parked and was measured.
func blockDone() {
	if atomicLoad32(&blockprofEver) == 0 {
		return
	}
	gp := getg()
	t0 := gp.blockt0
	if t0 == 0 {
		return
	}
	gp.blockt0 = 0
	blockevent(rt_nanotime() - t0)
}

// blockClear forgets a measured operation that ends in a panic.
func blockClear() {
	if atomicLoad32(&blockprofEver) != 0 {
		getg().blockt0 = 0
	}
}

// blockevent samples an event of cycles nanoseconds: always at or above the
// rate, else with probability cycles/rate (gc's blocksampled).
func blockevent(cycles int64) {
	if cycles <= 0 {
		cycles = 1
	}
	rate := int64(atomicLoad64(&blockprofilerate))
	if rate <= 0 || (rate > cycles && int64(cheaprand64()%uint64(rate)) > cycles) {
		return
	}
	saveblockevent(&blockProf, cycles, rate, false)
}

// mutexevent samples a contention event of cycles nanoseconds, one in rate.
func mutexevent(cycles int64) {
	if cycles < 0 {
		cycles = 0
	}
	rate := int64(atomicLoad64(&mutexprofilerate))
	if rate > 0 && cheaprand64()%uint64(rate) == 0 {
		saveblockevent(&mutexProf, cycles, rate, true)
	}
}

const (
	bprofDepth = 32
	bprofTab   = 1 << 12 // buckets per profile; events of further stacks are dropped
)

type bprofBucket struct {
	stk    [bprofDepth]uintptr
	nstk   int
	count  float64
	cycles int64
}

type bprofTable struct {
	lock mutex
	n    int
	tab  [bprofTab]*bprofBucket
}

var blockProf, mutexProf bprofTable

// bprofSkip reports whether the frame of function name stays out of a
// profile stack: the runtime's internals and the linkname shims of sync.
func bprofSkip(name string) bool {
	switch name {
	case "runtime.chanrecv1", "runtime.chanrecv2", "runtime.chansend1", "runtime.selectgo":
		return false
	}
	return hasPrefix(name, "runtime.") || hasPrefix(name, "sync.runtime_") || hasPrefix(name, "internal/sync.runtime_")
}

func hasPrefix(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }

func saveblockevent(t *bprofTable, cycles, rate int64, mutexEvent bool) {
	var buf [bprofDepth + 16]uintptr
	n := Callers(1, buf[:])
	i := 0
	for i < n {
		f := FuncForPC(buf[i] - 1)
		if f == nil || !bprofSkip(f.Name()) {
			break
		}
		i++
	}
	var stk [bprofDepth]uintptr
	nstk := copy(stk[:], buf[i:n])
	h := uintptr(nstk)
	for _, pc := range stk[:nstk] {
		h = (h ^ pc) * 0x100000001b3
	}
	var fresh *bprofBucket
	for {
		lock(&t.lock)
		j := h % bprofTab
		for k := 0; k < bprofTab; k++ {
			b := t.tab[j]
			if b == nil {
				if fresh == nil || t.n >= bprofTab*3/4 {
					break
				}
				t.tab[j] = fresh
				t.n++
				b = fresh
			}
			if b.nstk == nstk && b.stk == stk {
				switch {
				case mutexEvent:
					b.count += float64(rate)
					b.cycles += rate * cycles
				case cycles < rate:
					// Remove the sampling bias, as gc (golang.org/cl/299991).
					b.count += float64(rate) / float64(cycles)
					b.cycles += rate
				default:
					b.count++
					b.cycles += cycles
				}
				unlock(&t.lock)
				return
			}
			j = (j + 1) % bprofTab
		}
		full := t.n >= bprofTab*3/4
		unlock(&t.lock)
		if fresh != nil || full {
			return // the table is full: drop the event
		}
		// Allocate outside the lock, then insert.
		fresh = &bprofBucket{stk: stk, nstk: nstk}
	}
}

// bprofSnapshot copies the buckets of t.
func bprofSnapshot(t *bprofTable) []bprofBucket {
	lock(&t.lock)
	n := t.n
	unlock(&t.lock)
	out := make([]bprofBucket, 0, n)
	lock(&t.lock)
	for _, b := range t.tab {
		if b != nil && len(out) < cap(out) {
			out = append(out, *b)
		}
	}
	unlock(&t.lock)
	return out
}

func bprofCount(b *bprofBucket) int64 {
	c := int64(b.count)
	if c == 0 {
		c = 1 // callers divide by it, as in gc
	}
	return c
}

func bprofRecords(t *bprofTable, p []BlockProfileRecord) (n int, ok bool) {
	bs := bprofSnapshot(t)
	if len(bs) > len(p) {
		return len(bs), false
	}
	for i := range bs {
		p[i] = BlockProfileRecord{Count: bprofCount(&bs[i]), Cycles: bs[i].cycles}
		p[i].Stack0 = bs[i].stk
	}
	return len(bs), true
}

func bprofInternal(t *bprofTable, p []profilerecord.BlockProfileRecord) (n int, ok bool) {
	bs := bprofSnapshot(t)
	if len(bs) > len(p) {
		return len(bs), false
	}
	for i := range bs {
		p[i] = profilerecord.BlockProfileRecord{Count: bprofCount(&bs[i]), Cycles: bs[i].cycles,
			Stack: append([]uintptr(nil), bs[i].stk[:bs[i].nstk]...)}
	}
	return len(bs), true
}

// BlockProfile returns n, the number of records in the current blocking
// profile. If len(p) >= n, it copies the profile into p and returns n,
// true; otherwise it returns n, false.
func BlockProfile(p []BlockProfileRecord) (n int, ok bool) { return bprofRecords(&blockProf, p) }

// MutexProfile returns n, the number of records in the current mutex
// profile, as BlockProfile does.
func MutexProfile(p []BlockProfileRecord) (n int, ok bool) { return bprofRecords(&mutexProf, p) }

//go:linkname pprof_blockProfileInternal
func pprof_blockProfileInternal(p []profilerecord.BlockProfileRecord) (n int, ok bool) {
	return bprofInternal(&blockProf, p)
}

//go:linkname pprof_mutexProfileInternal
func pprof_mutexProfileInternal(p []profilerecord.BlockProfileRecord) (n int, ok bool) {
	return bprofInternal(&mutexProf, p)
}
