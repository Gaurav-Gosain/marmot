package model

// timerq: the timer heap and the fire queue of runtime/core/src/timer.c under rt_timer_reset
// and rt_timer_stop racing a fire, as read against the code at 73e1c4dd. Every access to the
// heap, the fire queue and a timer's state and idx is under tlock, so each critical section is
// one step; the steps between them are the allocations (rt_timer_new_stopped, the allocation
// in rt_timer_start), which take no lock.
//
// Actors. Goroutines run scripts of rt_timer_start ('s'), rt_timer_reset ('r') and
// rt_timer_stop ('p') on their own timer handle, and keep the handle reset returns. The fire
// path is timers_check (an M with a P): it moves a due timer from the heap to the fire queue
// (T_FIRED); and timerproc: it takes the head of the fire queue (T_DONE). Time is abstract:
// any timer in the heap can become due at any step, and arming makes it not due. The heap is
// a slot array with idx; siftup and siftdown are not modeled, because they only permute slots
// through hswap, which sets the idx of both slots it swaps. timers_check moves the due timers
// one per step, in any order, which allows more interleavings than the real loop.
//
// Checked in every state: a timer is in at most one of the heap and the fire queue, and at
// most once in each; theap[i]->idx == i for every slot; idx == -1 off the heap; and the state
// matches the place (T_PENDING in the heap, T_FIRED in the fire queue, else neither). The
// throws of heap_add and heap_remove never fire. Mutant: the reset before 73e1c4dd, which
// armed a replacement in rt_timer_start and took it out of the heap in a second critical
// section: the replacement fires in between and is then in the heap and the fire queue.

// Re-read for the huge-duration change (heap_add): heap_add clamps a deadline of INT64_MAX to
// INT64_MAX-1, so a timer at the end of time still counts as pending. Time is abstract here.

// Re-read for the checked table size (heap_add): the heap's growth now sizes the new array with
// rt_mulsize. The model bounds the heap (tqMaxT) and does not size arrays: no change.

// Re-read for the timer wake change (timers_check, timerproc): both set flags that only decide
// whether rt_ready wakes another P. The heap and fire queue steps are unchanged.

// Re-read for the deadline read under tlock (timer_add, rt_timer_reset): both tell the
// scheduler of a new first timer after they unlock (sched_timer_added), and before the change
// timer_add read t->when there. Added to the model: a sleep script ('z', rt_sleep with
// g->sleeptimer, an inline timer: timers_check runs sleep_wake itself), where the goroutine
// writes the deadline without the lock and parks, and its old M runs sleep_park (timer_add)
// and then the notify; the timer can fire, and the woken goroutine sleep again, before that
// notify. The resets ('r') notify after their critical section too. A deadline is a version
// (arm: one per write of t->when). Checked: the deadline each notify passes is the one its
// critical section set. Mutant: the read of t->when after the unlock, which passes the next
// sleep's deadline.

import (
	"fmt"
	"strings"
	"testing"
)

const (
	tqNone    = iota // allocated, zeroed (rt_timer_start before timer_add)
	tqPending        // T_PENDING
	tqFired          // T_FIRED
	tqStopped        // T_STOPPED
	tqDone           // T_DONE
)

const (
	tqMaxT = 10 // timers
	tqMaxG = 2  // goroutines
)

// the M that runs sleep_park for a goroutine
const (
	tqParkNone   = iota
	tqParkAdd    // timer_add's critical section
	tqParkNotify // after the unlock: sched_timer_added
)

type tqState struct {
	heap  [tqMaxT]int8
	tlen  int8
	fq    [tqMaxT]int8
	fqlen int8
	idx   [tqMaxT]int8
	st    [tqMaxT]uint8
	due   [tqMaxT]bool
	nt    int8
	pc    [tqMaxG]uint8 // index into the script
	sub   [tqMaxG]uint8 // step within rt_timer_reset
	h     [tqMaxG]int8  // the goroutine's handle
	t     [tqMaxG]int8  // fixed: fresh; old: the local t
	arm   [tqMaxT]int8  // writes of t->when: the deadline's version
	inl   [tqMaxT]bool  // an inline timer (itimer_new): timers_check runs it
	zt    [tqMaxG]int8  // g->sleeptimer, -1 none
	sleep [tqMaxG]bool  // parked in rt_sleep until its timer fires
	park  [tqMaxG]uint8 // the M that runs sleep_park (tqPark*)
	nv    [tqMaxG]int8  // the deadline sleep_park's timer_add set, read under tlock
	nvr   [tqMaxG]int8  // the deadline the reset set
}

type tqRun struct {
	scripts []string
	old     bool // the reset before 73e1c4dd
	noState bool // check only the place and idx invariant (for the mutant)
	late    bool // mutant: the notify reads t->when after the unlock
}

// notify: sched_timer_added after the unlock, for the deadline set (set) of timer t
func (r *tqRun) notify(s *tqState, t, set int8, who string) string {
	passed := set
	if r.late {
		passed = s.arm[t]
	}
	if passed != set {
		return fmt.Sprintf("%s: sched_timer_added gets deadline %d of timer %d, the add set %d", who, passed, t, set)
	}
	return ""
}

func (s *tqState) alloc(st uint8) (int8, string) {
	if s.nt == tqMaxT {
		return -1, "model bound: too many timers"
	}
	t := s.nt
	s.nt++
	s.idx[t], s.st[t] = -1, st
	return t, ""
}

func (s *tqState) inFq(t int8) int {
	n := 0
	for i := int8(0); i < s.fqlen; i++ {
		if s.fq[i] == t {
			n++
		}
	}
	return n
}

// heap_add; the throw is in the code since 73e1c4dd
func (r *tqRun) heapAdd(s *tqState, t int8) string {
	// t->next is set for every entry of the fire queue but its tail
	next := false
	for i := int8(0); i+1 < s.fqlen; i++ {
		next = next || s.fq[i] == t
	}
	if !r.old && (s.idx[t] >= 0 || s.st[t] == tqFired || next) {
		return "heap_add throws: adding a timer that is in the heap or the fire queue"
	}
	if s.tlen == tqMaxT {
		return "model bound: heap full"
	}
	s.idx[t] = s.tlen
	s.heap[s.tlen] = t
	s.tlen++
	return ""
}

// heap_remove; the throw is in the code since 73e1c4dd
func (r *tqRun) heapRemove(s *tqState, t int8) string {
	i := s.idx[t]
	if !r.old && (i < 0 || i >= s.tlen || s.heap[i] != t) {
		return "heap_remove throws: removing a timer that is not in the heap"
	}
	if i < 0 || i >= s.tlen {
		return fmt.Sprintf("heap_remove of timer %d through index %d outside the heap (tlen %d)", t, i, s.tlen)
	}
	s.tlen--
	last := s.tlen
	if i != last {
		s.heap[i], s.heap[last] = s.heap[last], s.heap[i]
		s.idx[s.heap[i]], s.idx[s.heap[last]] = i, last
	}
	s.heap[last] = -1
	s.idx[t] = -1
	return ""
}

// timer_add at 73e1c4dd: heap_add, then T_PENDING (the old code set the state first; within
// one critical section the order does not matter)
func (r *tqRun) timerAdd(s *tqState, t int8) string {
	if e := r.heapAdd(s, t); e != "" {
		return e
	}
	s.st[t], s.due[t] = tqPending, false
	return ""
}

func (r *tqRun) check(s *tqState) string {
	for t := int8(0); t < s.nt; t++ {
		inH := 0
		for i := int8(0); i < s.tlen; i++ {
			if s.heap[i] == t {
				inH++
			}
		}
		inQ := s.inFq(t)
		switch {
		case inH > 0 && inQ > 0:
			return fmt.Sprintf("timer %d is in the heap and the fire queue", t)
		case inH > 1:
			return fmt.Sprintf("timer %d is in the heap twice", t)
		case inQ > 1:
			return fmt.Sprintf("timer %d is in the fire queue twice", t)
		case inH == 0 && s.idx[t] != -1:
			return fmt.Sprintf("timer %d is not in the heap but has idx %d", t, s.idx[t])
		}
		if r.noState {
			continue
		}
		want := uint8(255)
		if inH > 0 {
			want = tqPending
		} else if inQ > 0 {
			want = tqFired
		}
		if want != 255 && s.st[t] != want || want == 255 && (s.st[t] == tqPending || s.st[t] == tqFired) {
			return fmt.Sprintf("timer %d has state %d (in heap %d, in fire queue %d)", t, s.st[t], inH, inQ)
		}
	}
	for i := int8(0); i < s.tlen; i++ {
		if s.idx[s.heap[i]] != i {
			return fmt.Sprintf("heap slot %d holds timer %d with idx %d", i, s.heap[i], s.idx[s.heap[i]])
		}
	}
	return ""
}

type tqMove struct {
	s   tqState
	err string
	why string
}

func (r *tqRun) moves(s tqState) []tqMove {
	var out []tqMove
	add := func(n tqState, err, why string) { out = append(out, tqMove{n, err, why}) }
	// time: a timer in the heap becomes due
	for i := int8(0); i < s.tlen; i++ {
		if t := s.heap[i]; !s.due[t] {
			n := s
			n.due[t] = true
			add(n, "", fmt.Sprintf("timer %d due", t))
		}
	}
	// timers_check: a due timer moves to the fire queue; an inline one runs at once
	for i := int8(0); i < s.tlen; i++ {
		if t := s.heap[i]; s.due[t] && s.inl[t] {
			n := s
			e := r.heapRemove(&n, t)
			n.st[t] = tqDone
			for g := range n.zt {
				if n.zt[g] == t && n.sleep[g] {
					n.sleep[g] = false // sleep_wake: rt_sleep returns
					n.pc[g]++
					n.sub[g] = 0
				}
			}
			add(n, e, fmt.Sprintf("timers_check runs inline timer %d", t))
		}
	}
	for i := int8(0); i < s.tlen; i++ {
		if t := s.heap[i]; s.due[t] && !s.inl[t] {
			n := s
			e := r.heapRemove(&n, t)
			n.st[t] = tqFired
			n.fq[n.fqlen] = t
			n.fqlen++
			add(n, e, fmt.Sprintf("timers_check fires timer %d", t))
		}
	}
	// timerproc: the head of the fire queue runs
	if s.fqlen > 0 {
		n := s
		t := n.fq[0]
		copy(n.fq[:], n.fq[1:n.fqlen])
		n.fqlen--
		n.fq[n.fqlen] = 0
		n.st[t] = tqDone
		add(n, "", fmt.Sprintf("timerproc runs timer %d", t))
	}
	// the M that runs sleep_park
	for g := range r.scripts {
		switch t := s.zt[g]; s.park[g] {
		case tqParkAdd:
			n := s
			e := r.timerAdd(&n, t)
			n.nv[g] = n.arm[t]
			n.park[g] = tqParkNotify
			add(n, e, fmt.Sprintf("M of G%d: sleep_park timer_add", g))
		case tqParkNotify:
			n := s
			e := r.notify(&n, t, n.nv[g], fmt.Sprintf("M of G%d after timer_add", g))
			n.park[g] = tqParkNone
			add(n, e, fmt.Sprintf("M of G%d: sched_timer_added", g))
		}
	}
	for g, sc := range r.scripts {
		if int(s.pc[g]) == len(sc) || s.sleep[g] {
			continue
		}
		n := s
		done := func() { n.pc[g]++; n.sub[g] = 0; n.t[g] = -1 }
		var e string
		op := sc[s.pc[g]]
		why := fmt.Sprintf("G%d %c.%d", g, op, s.sub[g])
		switch op {
		case 's': // rt_timer_start: allocate (zeroed), timer_add
			var t int8
			if t, e = n.alloc(tqNone); e == "" {
				e = r.timerAdd(&n, t)
				n.h[g] = t
			}
			done()
		case 'p': // rt_timer_stop
			if t := n.h[g]; n.st[t] == tqPending {
				e = r.heapRemove(&n, t)
				n.st[t] = tqStopped
			}
			done()
		case 'z': // rt_sleep
			if n.sub[g] == 0 { // write the deadline, no lock
				if n.zt[g] < 0 {
					var t int8
					if t, e = n.alloc(tqNone); e == "" {
						n.inl[t] = true
						n.zt[g] = t
					}
				}
				if e == "" {
					n.arm[n.zt[g]]++
					n.sub[g] = 1
				}
			} else if n.park[g] == tqParkNone { // rt_park: sleep_park runs on the old M
				n.sleep[g] = true
				n.park[g] = tqParkAdd
			} else {
				continue // the M of the last sleep is still in sleep_park
			}
		case 'r':
			if r.old {
				e = r.resetOld(&n, g, done)
			} else {
				e = r.reset(&n, g, done)
			}
		}
		add(n, e, why)
	}
	return out
}

// rt_timer_reset at 73e1c4dd
func (r *tqRun) reset(n *tqState, g int, done func()) string {
	switch n.sub[g] {
	case 0: // under tlock to the end
		t := n.h[g]
		if t < 0 || n.st[t] == tqFired {
			if n.t[g] < 0 {
				n.sub[g] = 1 // unlock, allocate a fresh timer
				return ""
			}
			t = n.t[g]
		}
		if n.st[t] == tqPending {
			if e := r.heapRemove(n, t); e != "" {
				return e
			}
		}
		n.arm[t]++ // t->when = when
		e := r.heapAdd(n, t)
		n.st[t], n.due[t] = tqPending, false
		n.h[g] = t
		n.nvr[g] = n.arm[t]
		n.sub[g] = 2
		return e
	case 2: // after the unlock: sched_timer_added(when)
		e := r.notify(n, n.h[g], n.nvr[g], fmt.Sprintf("G%d after rt_timer_reset", g))
		done()
		return e
	default: // rt_timer_new_stopped, no lock
		f, e := n.alloc(tqStopped)
		n.t[g] = f
		n.sub[g] = 0
		return e
	}
}

// rt_timer_reset before 73e1c4dd
func (r *tqRun) resetOld(n *tqState, g int, done func()) string {
	switch n.sub[g] {
	case 0: // first critical section
		t := n.h[g]
		var e string
		if n.st[t] == tqPending {
			e = r.heapRemove(n, t)
		} else if n.st[t] == tqFired {
			t = -1 // still in the fire queue: it fires as armed before
		}
		if t >= 0 {
			n.st[t] = tqStopped
			n.t[g], n.sub[g] = t, 3
		} else {
			n.sub[g] = 1
		}
		return e
	case 1: // rt_timer_start: allocate, timer_add (armed)
		t, e := n.alloc(tqNone)
		if e == "" {
			e = r.timerAdd(n, t)
		}
		n.t[g], n.sub[g] = t, 2
		return e
	case 2: // second critical section: stop it to set the rest
		t := n.t[g]
		var e string
		if n.st[t] == tqPending {
			e = r.heapRemove(n, t)
		}
		n.st[t] = tqStopped
		n.sub[g] = 3
		return e
	default: // set the fields (no lock), timer_add
		t := n.t[g]
		e := r.timerAdd(n, t)
		n.h[g] = t
		done()
		return e
	}
}

// explore: BFS from the start state; the first violation with its trace, and the state count
func (r *tqRun) explore() (int, string) {
	var s0 tqState
	for i := range s0.heap {
		s0.heap[i] = -1
		s0.idx[i] = -1
	}
	for g := range s0.h {
		s0.h[g], s0.t[g], s0.zt[g] = -1, -1, -1
	}
	type node struct {
		parent *node
		why    string
	}
	seen := map[tqState]*node{s0: {}}
	work := []tqState{s0}
	trace := func(n *node, last string) string {
		var steps []string
		steps = append(steps, last)
		for ; n != nil && n.why != ""; n = n.parent {
			steps = append(steps, n.why)
		}
		for i, j := 0, len(steps)-1; i < j; i, j = i+1, j-1 {
			steps[i], steps[j] = steps[j], steps[i]
		}
		return strings.Join(steps, ", ")
	}
	for len(work) > 0 {
		s := work[0]
		work = work[1:]
		for _, m := range r.moves(s) {
			if m.err == "" {
				m.err = r.check(&m.s)
			}
			if m.err != "" {
				return len(seen), m.err + " after: " + trace(seen[s], m.why)
			}
			if _, ok := seen[m.s]; !ok {
				seen[m.s] = &node{seen[s], m.why}
				work = append(work, m.s)
			}
		}
	}
	return len(seen), ""
}

var tqConfigs = [][]string{
	{"srrr"},
	{"srprr"},
	{"sprrp"},
	{"srr", "srr"},
	{"srpr", "sr"},
	{"sprr", "srp"},
	{"zzz"},
	{"zz", "zz"},
	{"zz", "srr"},
}

func TestTimerQueue(t *testing.T) {
	for _, c := range tqConfigs {
		r := &tqRun{scripts: c}
		n, bad := r.explore()
		if bad != "" {
			t.Errorf("%v: %s", c, bad)
			continue
		}
		t.Logf("%v: %d states, no violation", c, n)
	}
}

func TestTimerQueueBefore73e1c4dd(t *testing.T) {
	r := &tqRun{scripts: []string{"srr"}, old: true, noState: true}
	_, bad := r.explore()
	if !strings.Contains(bad, "in the heap and the fire queue") {
		t.Fatalf("the reset before 73e1c4dd is not caught: %q", bad)
	}
	t.Log(bad)
}

func TestTimerQueueNotifyAfterUnlock(t *testing.T) {
	r := &tqRun{scripts: []string{"zz"}, late: true}
	_, bad := r.explore()
	if !strings.Contains(bad, "sched_timer_added gets deadline") {
		t.Fatalf("the read of t->when after the unlock is not caught: %q", bad)
	}
	t.Log(bad)
}
