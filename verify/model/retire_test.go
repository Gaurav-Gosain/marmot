package model

// retire: GOMAXPROCS lowered while goroutines wait in the local run queue of a P that the
// stop takes from a syscall (runtime/core sched.c procs_set, stop_the_world,
// start_the_world, rt_entersyscall, rt_exitsyscall, retake, handoffp, findrunnable,
// stealwork), as a transition system with per-P run queues.
//
// Abstractions. Goroutine G0 calls GOMAXPROCS(n): stop_the_world, procs_set's resize and
// id swap (the caller's P trades slot and id with a live P that no M holds, else slot 0),
// then start_the_world. Goroutine G1 starts workers into its P's local run queue (runqput,
// then wakep), enters a syscall and leaves it. A P in a syscall belongs to no M:
// the stop (CAS P_SYSCALL to P_GCSTOP) or retake (CAS to P_IDLE, then handoffp)
// can take it, and G1's exit CAS then fails: it takes an idle P or queues itself on the
// global queue (REQ_EXITSYSCALL). Every other M runs the scheduler loop of findrunnable on
// its P, one step at a time: it acks a pending stop, retires a P at or above GOMAXPROCS
// (its run queue goes to the global queue first), runs from the local queue, then the
// global queue, then steals one goroutine from a P that is not P_DEAD (stealwork), else it
// idles the P. wakep starts an M on an idle P. Workers run to completion in one step. Each
// sched.lock section is one step.
//
// Check: from every reachable state the final state (G0 and G1 done, every worker run) is
// still reachable. Before the fix, start_the_world retired a P that no M held and left its
// run queue in place: nothing steals from a P_DEAD P, and the workers never ran (the
// tracestress hang; catcher tests/run/sched/gomaxprocs_retired_runq).
//
// Re-read 2026-12-14 (procs_set): the id swap now writes trace events (GoStop and
// ProcStop on the old id, ProcStart and GoStart on the new one) inside the same
// sched.lock section. Owners, ids and run queues move as before: the model holds.

import (
	"fmt"
	"strings"
	"testing"
)

const (
	rpIdle = iota
	rpRun
	rpSys
	rpStop
	rpDead
)

// owner of a P
const (
	roNone = -1 // no M (idle, in a syscall, stopped without an M, dead)
	roG0   = 0
	roG1   = 1
	roM    = 2 // an M in the scheduler loop
)

type rP struct {
	st, own int
	q       []int // local run queue: goroutine ids
}

type rstate struct {
	ps       []rP
	nprocs   int
	newN     int // G0's GOMAXPROCS argument
	gcw      bool
	stopwait int
	glob     []int // global run queue; id 1 is G1 queued by its syscall exit
	g0, g1   int   // program counters
	g0p, g1p int   // slot of the P each holds; -1 none
	g1stale  bool  // G1's P was taken during its syscall
	workers  int   // ids 2 .. workers+1
	ran      uint64
	fix      bool // start_the_world moves the run queue of a P it retires to the global queue
}

func (s *rstate) clone() *rstate {
	t := *s
	t.ps = make([]rP, len(s.ps))
	for i, p := range s.ps {
		t.ps[i] = rP{st: p.st, own: p.own, q: append([]int(nil), p.q...)}
	}
	t.glob = append([]int(nil), s.glob...)
	return &t
}

func (s *rstate) key() string {
	var b strings.Builder
	for _, p := range s.ps {
		fmt.Fprint(&b, p.st, p.own, p.q, ";")
	}
	fmt.Fprint(&b, s.nprocs, s.gcw, s.stopwait, s.glob, s.g0, s.g1, s.g0p, s.g1p, s.g1stale, s.ran)
	return b.String()
}

func (s *rstate) final() bool {
	all := uint64(1)<<(s.workers+2) - 4
	return s.g0 == 4 && s.g1 == 4 && s.ran&all == all
}

func (s *rstate) idle() int {
	for i, p := range s.ps {
		if p.st == rpIdle && p.own == roNone {
			return i
		}
	}
	return -1
}

// wakep: an M starts on an idle P.
func (s *rstate) wakep() {
	if i := s.idle(); i >= 0 {
		s.ps[i].st, s.ps[i].own = rpRun, roM
	}
}

// run: goroutine id runs to completion (G1, queued after its syscall, finishes).
func (s *rstate) run(id int) {
	s.ran |= 1 << id
	if id == 1 {
		s.g1 = 4
	}
}

// handoffp of a P with no M (sysmon's retake).
func (s *rstate) handoffp(i int) {
	p := &s.ps[i]
	switch {
	case len(p.q) > 0 || len(s.glob) > 0:
		p.st, p.own = rpRun, roM
	case s.gcw:
		p.st = rpStop
		s.stopwait--
	case i >= s.nprocs:
		p.st = rpDead
	default:
		p.st = rpIdle
	}
}

// swap: procs_set's id swap of slots a and b (owners and run queues move with the P).
func (s *rstate) swap(a, b int) {
	s.ps[a], s.ps[b] = s.ps[b], s.ps[a]
	for _, gp := range []*int{&s.g0p, &s.g1p} {
		switch *gp {
		case a:
			*gp = b
		case b:
			*gp = a
		}
	}
}

func (s *rstate) moves() []rmove {
	var out []rmove
	add := func(l string, t *rstate) { out = append(out, rmove{l, t}) }
	// G0: GOMAXPROCS(newN)
	switch s.g0 {
	case 0: // stop_the_world: one sched.lock section
		t := s.clone()
		t.gcw = true
		t.stopwait = 0
		for i := range t.ps {
			p := &t.ps[i]
			switch {
			case i == t.g0p:
				p.st = rpStop
			case p.st == rpSys:
				p.st, p.own = rpStop, roNone
				t.g1stale = true
			case p.st == rpIdle:
				p.st = rpStop
			case p.st == rpRun:
				t.stopwait++
			}
		}
		add("G0 stop_the_world", t)
	case 1: // wait for stopwait == 0, then the resize and the id swap
		if s.stopwait == 0 {
			t := s.clone()
			t.nprocs = t.newN
			if t.g0p >= t.nprocs {
				q := 0
				for i := 0; i < t.nprocs; i++ {
					if t.ps[i].own == roNone {
						q = i
						break
					}
				}
				t.swap(t.g0p, q)
			}
			add("G0 procs_set resize", t)
		}
	case 2: // start_the_world
		t := s.clone()
		for i := range t.ps {
			p := &t.ps[i]
			if p.st != rpStop {
				continue
			}
			switch {
			case p.own != roNone:
				p.st = rpRun
			case i < t.nprocs:
				p.st = rpIdle
			default:
				if t.fix {
					t.glob = append(t.glob, p.q...)
					p.q = nil
				}
				p.st = rpDead
			}
		}
		t.gcw = false
		work := len(t.glob) > 0
		for i, p := range t.ps {
			if i != t.g0p && p.st != rpDead && len(p.q) > 0 {
				work = true
			}
		}
		if work {
			t.wakep()
		}
		add(fmt.Sprintf("G0 start_the_world (work %v)", work), t)
	case 3: // GOMAXPROCS returns; G0 exits and its M enters the scheduler loop
		t := s.clone()
		t.ps[t.g0p].own = roM
		t.g0p = -1
		add("G0 done", t)
	}
	for i := range out { // only G0's moves so far
		out[i].s.g0 = s.g0 + 1
	}
	// G1: start workers, syscall, exit
	if s.g1p >= 0 && s.ps[s.g1p].own == roG1 && s.ps[s.g1p].st == rpRun {
		i := s.g1p
		if s.gcw { // sched_stop_self at a safepoint
			t := s.clone()
			t.ps[i].st = rpStop
			t.stopwait--
			add("G1 stops", t)
		}
		if s.g1 == 1 { // rt_entersyscall: the stop may have counted the P as running
			t := s.clone()
			t.ps[i].st, t.ps[i].own = rpSys, roNone
			t.g1 = 2
			add("G1 enters syscall", t)
		}
		if !s.gcw {
			switch s.g1 {
			case 0:
				t := s.clone()
				for w := 0; w < s.workers; w++ {
					t.ps[i].q = append(t.ps[i].q, w+2)
				}
				t.wakep()
				t.g1 = 1
				add("G1 starts workers", t)
			case 3:
				t := s.clone()
				t.ps[i].own = roM
				t.g1p = -1
				t.g1 = 4
				add("G1 done", t)
			}
		}
	}
	if s.g1 == 2 {
		i := s.g1p
		if s.ps[i].st == rpSys && !s.g1stale {
			t := s.clone()
			t.ps[i].st, t.ps[i].own = rpRun, roG1
			t.g1 = 3
			add("G1 exit CAS wins", t)
		} else if s.ps[i].st == rpSys && s.gcw {
			// rt_entersyscall saw gcwaiting: CAS P_SYSCALL to P_GCSTOP and count it
			t := s.clone()
			t.ps[i].st = rpStop
			t.stopwait--
			t.g1stale = true
			add("G1 entersyscall stops its P", t)
		}
		if s.g1stale || s.ps[i].st != rpSys {
			t := s.clone()
			if j := t.idle(); j >= 0 && !t.gcw {
				t.ps[j].st, t.ps[j].own = rpRun, roG1
				t.g1p = j
				t.g1 = 3
				add("G1 exit takes an idle P", t)
			} else {
				t.glob = append(t.glob, 1)
				t.g1p = -1
				t.g1 = 5
				add("G1 exit queues itself", t)
			}
		}
		if s.ps[i].st == rpSys && !s.g1stale {
			t := s.clone()
			t.ps[i].own = roNone
			t.g1stale = true
			t.handoffp(i)
			add("sysmon retakes G1's P", t)
		}
	}
	// Ms in the scheduler loop
	for i, p := range s.ps {
		if p.own != roM || (p.st != rpRun) {
			continue
		}
		t := s.clone()
		tp := &t.ps[i]
		switch {
		case s.gcw:
			tp.st = rpStop
			t.stopwait--
			add(fmt.Sprintf("M on P%d stops", i), t)
		case i >= s.nprocs:
			t.glob = append(t.glob, tp.q...)
			tp.q = nil
			tp.st, tp.own = rpDead, roNone
			if len(t.glob) > 0 {
				t.wakep()
			}
			add(fmt.Sprintf("M retires P%d", i), t)
		case len(p.q) > 0:
			id := tp.q[0]
			tp.q = tp.q[1:]
			t.run(id)
			add(fmt.Sprintf("M on P%d runs g%d", i, id), t)
		case len(s.glob) > 0:
			id := t.glob[0]
			t.glob = t.glob[1:]
			t.run(id)
			add(fmt.Sprintf("M on P%d runs g%d from the global queue", i, id), t)
		default:
			stole := false
			for j, v := range s.ps {
				if j == i || v.st == rpDead || len(v.q) == 0 {
					continue
				}
				u := s.clone()
				id := u.ps[j].q[0]
				u.ps[j].q = u.ps[j].q[1:]
				u.run(id)
				add(fmt.Sprintf("M on P%d steals g%d from P%d", i, id, j), u)
				stole = true
			}
			if !stole {
				tp.st, tp.own = rpIdle, roNone
				add(fmt.Sprintf("M idles P%d", i), t)
			}
		}
	}
	return out
}

type rmove struct {
	label string
	s     *rstate
}

// retireCheck explores all states and returns a shortest trace to a state from which the
// final state cannot be reached, or nil.
func retireCheck(s0 *rstate) ([]string, int) {
	type node struct {
		s      *rstate
		parent string
		label  string
		depth  int
	}
	nodes := map[string]*node{}
	pred := map[string][]string{}
	k0 := s0.key()
	nodes[k0] = &node{s: s0}
	order := []string{k0}
	for qi := 0; qi < len(order); qi++ {
		k := order[qi]
		for _, m := range nodes[k].s.moves() {
			mk := m.s.key()
			pred[mk] = append(pred[mk], k)
			if _, ok := nodes[mk]; !ok {
				nodes[mk] = &node{s: m.s, parent: k, label: m.label, depth: nodes[k].depth + 1}
				order = append(order, mk)
			}
		}
	}
	good := map[string]bool{}
	var work []string
	for k, n := range nodes {
		if n.s.final() {
			good[k] = true
			work = append(work, k)
		}
	}
	for len(work) > 0 {
		k := work[len(work)-1]
		work = work[:len(work)-1]
		for _, p := range pred[k] {
			if !good[p] {
				good[p] = true
				work = append(work, p)
			}
		}
	}
	for _, k := range order { // BFS order: the first bad state has a shortest trace
		if good[k] {
			continue
		}
		var trace []string
		for x := k; nodes[x].parent != ""; x = nodes[x].parent {
			trace = append([]string{nodes[x].label}, trace...)
		}
		return append(trace, "stuck in: "+k), len(nodes)
	}
	return nil, len(nodes)
}

// newRetire: nps Ps all running at GOMAXPROCS nps; G0 on slot g0p lowers it to newN, G1 on
// slot g1p starts workers; the other Ps run the scheduler loop.
func newRetire(nps, newN, g0p, g1p, workers int, fix bool) *rstate {
	s := &rstate{nprocs: nps, newN: newN, g0p: g0p, g1p: g1p, workers: workers, fix: fix}
	for i := 0; i < nps; i++ {
		own := roM
		switch i {
		case g0p:
			own = roG0
		case g1p:
			own = roG1
		}
		s.ps = append(s.ps, rP{st: rpRun, own: own})
	}
	return s
}

type retireCase struct{ nps, newN, g0p, g1p, workers int }

// The caller on slot 0 retires G1's P directly; the caller on a retired slot swaps ids with
// the P that the stop took from G1's syscall, which then carries the retired id.
var retireCases = []retireCase{{2, 1, 0, 1, 1}, {2, 1, 0, 1, 2}, {2, 1, 1, 0, 1}, {3, 1, 0, 2, 1}, {3, 1, 2, 1, 1}, {3, 2, 0, 2, 2}}

// Before the fix the model finds the lost workers.
func TestRetireRunqLostBeforeFix(t *testing.T) {
	for _, c := range retireCases {
		trace, n := retireCheck(newRetire(c.nps, c.newN, c.g0p, c.g1p, c.workers, false))
		t.Logf("%v: %d states", c, n)
		if trace != nil {
			t.Logf("workers left on a retired P:\n  %s", strings.Join(trace, "\n  "))
			return
		}
	}
	t.Fatal("the lost run queue of a retired P is not found: update the model to the runtime")
}

// With the fix, no state is stuck.
func TestRetireRunqFixed(t *testing.T) {
	for _, c := range retireCases {
		trace, n := retireCheck(newRetire(c.nps, c.newN, c.g0p, c.g1p, c.workers, true))
		t.Logf("%v: %d states", c, n)
		if trace != nil {
			t.Errorf("%v: stuck after:\n  %s", c, strings.Join(trace, "\n  "))
		}
	}
}
