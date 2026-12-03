// The goroutine and thread creation profiles, as gc's: GoroutineProfile,
// ThreadCreateProfile and the records runtime/pprof reads (with each
// goroutine's labels). The other goroutines' stacks come from rt_gstacks,
// which stops the world while it reads them; a goroutine that is running
// on another thread at that moment is listed without frames.
//
// Pure file.

package runtime

import (
	"internal/profilerecord"
	"unsafe"
)

// goroutineStacks returns the calling goroutine's stack and then every
// other user goroutine's, with each one's *g (nil when not known).
func goroutineStacks() (stks [][]uintptr, gs []*g) {
	var pcs [64]uintptr
	k := callers(getcallerfp(), 0, pcs[:])
	stks = append(stks, append([]uintptr(nil), pcs[:k]...))
	gs = append(gs, getg())
	cnt := rt_gstacks(nil, 0)
	for {
		recs := make([]gstackRec, cnt+cnt/4+16)
		m := rt_gstacks(unsafe.Pointer(&recs[0]), len(recs))
		if m > len(recs) {
			cnt = m // more goroutines meanwhile: read again
			continue
		}
		for i := range recs[:m] {
			r := &recs[i]
			stks = append(stks, append([]uintptr(nil), r.pc[:r.n]...))
			gs = append(gs, (*g)(r.slot))
		}
		return stks, gs
	}
}

// GoroutineProfile returns n, the number of records in the active
// goroutine stack profile. If len(p) >= n, GoroutineProfile copies the
// profile into p and returns n, true. If len(p) < n, GoroutineProfile does
// not change p and returns n, false.
func GoroutineProfile(p []StackRecord) (n int, ok bool) {
	stks, _ := goroutineStacks()
	if len(stks) > len(p) {
		return len(stks), false
	}
	for i, s := range stks {
		p[i] = StackRecord{}
		copy(p[i].Stack0[:], s)
	}
	return len(stks), true
}

//go:linkname pprof_goroutineProfileWithLabels
func pprof_goroutineProfileWithLabels(p []profilerecord.StackRecord, labels []unsafe.Pointer) (n int, ok bool) {
	stks, gs := goroutineStacks()
	if len(stks) > len(p) || (labels != nil && len(stks) > len(labels)) {
		return len(stks), false
	}
	for i, s := range stks {
		p[i] = profilerecord.StackRecord{Stack: s}
		if labels != nil {
			labels[i] = nil
			if gs[i] != nil {
				labels[i] = gs[i].labels
			}
		}
	}
	return len(stks), true
}

// ThreadCreateProfile returns n, the number of records in the thread
// creation profile: one per thread the runtime has created. The runtime
// starts its threads from the scheduler, not from Go code, so the records
// have no frames.
func ThreadCreateProfile(p []StackRecord) (n int, ok bool) {
	n = int(rt_thread_count())
	if n > len(p) {
		return n, false
	}
	for i := range p[:n] {
		p[i] = StackRecord{}
	}
	return n, true
}

//go:linkname pprof_threadCreateInternal
func pprof_threadCreateInternal(p []profilerecord.StackRecord) (n int, ok bool) {
	n = int(rt_thread_count())
	if n > len(p) {
		return n, false
	}
	for i := range p[:n] {
		p[i] = profilerecord.StackRecord{}
	}
	return n, true
}

//go:linkname rt_thread_count rt_thread_count
func rt_thread_count() int32
