package model

// gcconc: the concurrent GC cycle of runtime/core (gc.c gc_collect_body with MARMOT_GC_CONC=1;
// lock.c rt_lock, rt_unlock, rt_lock_nocount; sched.c rt_entersyscall, rt_exitsyscall, retake,
// handoffp), as a transition system. Pinned in pins.txt.
//
// Goroutines run scripts: 'L' rt_lock of one runtime mutex R, 'U' rt_unlock of R, 'a' an
// allocation past the goal, which enters gc_collect_body. An M that waits for R sleeps in the
// kernel and keeps its P. gc_collect_body (not forced): with the fix of e4a12d87, return when
// the M holds an rt_mutex (m->rtlocks > 0); else take gc_mu inside a syscall bracket (the P is
// free for others while it waits), return if a cycle ended meanwhile (num_gc moved); else
// the first stop (the cycle begins), the mark inside a syscall bracket, rt_exitsyscall (which
// needs a P: its own if nobody took it, an idle one, or the global run queue), the second
// stop (the cycle ends), and rt_unlock_nocount(gc_mu). A stop of the world is one step. Before
// the rt_mutex count every M could be stopped, a sleeper on R included; with it (rtfix) a stop
// waits until no other M holds R or sleeps on it (rt_lock counts m->rtlocks before it tries the
// word, and rt_safepoint and sigurg leave such an M running). sysmon
// retakes a P in a syscall and hands it to a queued goroutine or idles it.
//
// Checked: from every reachable state every goroutine can still finish (no deadlock), and,
// with the fix, no M waits for a cycle or starts one while it holds R. Before the fix the
// deadlock of e4a12d87 is found: the holder of R waits on gc_mu, the Ms that wait for R keep
// every P, and the collector leaves its mark and finds no P.

// Re-read at 9c608f07 (gc_collect_body): the return when the M is pinned (m->locks > 0,
// 11a1c77f) is another cycle not started, like the rt_mutex return modeled here; the pool
// cleanup at the stop (ce85a874) runs with the world stopped and is no scheduling point.

// Re-read for the rt_mutex count (pins of gc_collect_body, rt_lock, rt_unlock): the return
// when the M holds an rt_mutex now holds in every mode, not only with MARMOT_GC_CONC (the 'a'
// of a holder, as modeled with fix); the stops wait for the holders and sleepers of R (rtBusy).

// Re-read for the finalizer order change (gc_collect_body): finalizer referents are marked
// before the clear of weak pointers and finalizers queued after it, inside the same mark phase;
// no lock, stop or syscall bracket moved.

// Re-read for the deferred sweep (gc_collect_body, sweep_background; bg): a cycle the program
// did not force ends its second stop without sweeping, starts the world, moves gc_done (a
// waiter in gc_wait_mu gives up and leaves its syscall bracket without gc_mu), then sweeps in a
// syscall bracket while it still holds gc_mu, unlocks gc_mu, and only then takes a P again
// (rt_exitsyscall). The sweep takes only the heap's spin lock, no rt_mutex and no stop.

import (
	"fmt"
	"strings"
	"testing"
)

const (
	cRun       = iota // between actions
	cLockR            // rt_lock(R): takes it or sleeps with its P
	cMuWait           // in a syscall bracket: waiting for gc_mu
	cMuExit           // has gc_mu: rt_exitsyscall
	cCheck            // num_gc moved: unlock and return; else stop 1
	cMark             // in a syscall bracket: the mark beside the program
	cMarkExit         // rt_exitsyscall after the mark
	cStop2            // the second stop, then unlock gc_mu
	cSweep            // bg: in a syscall bracket after the second stop, gc_mu held: the sweep
	cSweepExit        // bg: gc_mu unlocked: rt_exitsyscall
	cGiveUp           // bg: gc_wait_mu saw gc_done move: rt_exitsyscall without gc_mu
	cDone
)

type cg struct {
	pc     int
	script string
	p      int  // P held; -1 none
	queued bool // on the global run queue, waiting for a P (resumes at pc)
	locks  int  // rt_mutexes held (m->rtlocks)
	gen    int  // num_gc at entry to gc_collect_body
}

type cstate struct {
	owner []int // goroutine holding the P; -1 idle
	sys   []bool
	gs    []cg
	r     int // holder of R, -1 free
	mu    int // holder of gc_mu, -1 free
	cycle bool
	numgc int
	fix   bool
	rtfix bool // a stop waits for every M that counts R (m->rtlocks > 0): its holder and sleepers
	bg    bool // the deferred sweep after the second stop (gc_mu held through it)
}

// rtBusy: with rtfix, an M other than i counts R (it holds R or sleeps on it), so a stop of
// the world waits for it: sigurg and rt_safepoint do not stop an M with m->rtlocks > 0.
func (s *cstate) rtBusy(i int) bool {
	if !s.rtfix {
		return false
	}
	for j, g := range s.gs {
		if j != i && g.pc != cDone && (g.locks > 0 || g.pc == cLockR) {
			return true
		}
	}
	return false
}

func (s *cstate) clone() *cstate {
	t := *s
	t.owner = append([]int(nil), s.owner...)
	t.sys = append([]bool(nil), s.sys...)
	t.gs = append([]cg(nil), s.gs...)
	return &t
}

func (s *cstate) key() string {
	var b strings.Builder
	fmt.Fprint(&b, s.owner, s.sys, s.r, s.mu, s.cycle, s.numgc, "|")
	for _, g := range s.gs {
		fmt.Fprint(&b, g.pc, g.script, g.p, g.queued, g.locks, g.gen-s.numgc, ";")
	}
	return b.String()
}

func (s *cstate) idleP() int {
	for p, o := range s.owner {
		if o == -1 {
			return p
		}
	}
	return -1
}

// enter: rt_entersyscall, the P stays named for the CAS of the exit
func (s *cstate) enter(i int) { s.sys[s.gs[i].p] = true }

// exit: rt_exitsyscall; false: queued without a P
func (s *cstate) exit(i int) bool {
	g := &s.gs[i]
	if g.p >= 0 && s.sys[g.p] && s.owner[g.p] == i {
		s.sys[g.p] = false
		return true
	}
	g.p = -1
	if p := s.idleP(); p >= 0 {
		s.owner[p], g.p = i, p
		return true
	}
	g.queued = true
	return false
}

func (s *cstate) release(i int) {
	if p := s.gs[i].p; p >= 0 {
		s.owner[p], s.sys[p] = -1, false
		s.gs[i].p = -1
	}
}

func (s *cstate) moves() []move2 {
	var out []move2
	add := func(l string, t *cstate) { out = append(out, move2{l, t}) }
	for i := range s.gs {
		g := s.gs[i]
		if g.queued || g.pc == cDone {
			continue
		}
		t := s.clone()
		tg := &t.gs[i]
		switch g.pc {
		case cRun:
			if g.script == "" {
				tg.pc = cDone
				t.release(i)
				add(fmt.Sprintf("g%d exits", i), t)
				continue
			}
			a := g.script[0]
			tg.script = g.script[1:]
			switch a {
			case 'L':
				tg.pc = cLockR
				add(fmt.Sprintf("g%d rt_lock(R)", i), t)
			case 'U':
				t.r = -1
				tg.locks--
				add(fmt.Sprintf("g%d rt_unlock(R)", i), t)
			case 'a':
				if s.fix && g.locks > 0 {
					add(fmt.Sprintf("g%d allocates past the goal holding R: no cycle (fix)", i), t)
					continue
				}
				tg.gen = s.numgc
				t.enter(i)
				tg.pc = cMuWait
				add(fmt.Sprintf("g%d gc_collect_body: waits for gc_mu in a syscall", i), t)
			}
		case cLockR:
			if s.r == -1 {
				t.r = i
				tg.locks++
				tg.pc = cRun
				add(fmt.Sprintf("g%d takes R", i), t)
			} // else: asleep with its P until R is free
		case cMuWait:
			if s.mu == -1 {
				t.mu = i
				tg.pc = cMuExit
				add(fmt.Sprintf("g%d takes gc_mu", i), t)
			} else if s.bg && s.numgc != g.gen {
				tg.pc = cGiveUp
				add(fmt.Sprintf("g%d gc_wait_mu: gc_done moved, gives up gc_mu", i), t)
			}
		case cGiveUp, cSweepExit:
			tg.pc = cRun
			if t.exit(i) {
				add(fmt.Sprintf("g%d exitsyscall with P%d", i, tg.p), t)
			} else {
				add(fmt.Sprintf("g%d exitsyscall: no P, queued", i), t)
			}
		case cSweep:
			t.mu = -1
			tg.pc = cSweepExit
			add(fmt.Sprintf("g%d sweep done, unlocks gc_mu", i), t)
		case cMuExit:
			tg.pc = cCheck
			if t.exit(i) {
				add(fmt.Sprintf("g%d exitsyscall with P%d", i, tg.p), t)
			} else {
				add(fmt.Sprintf("g%d exitsyscall: no P, queued", i), t)
			}
		case cCheck:
			if s.numgc != g.gen { // a cycle ended meanwhile
				t.mu = -1
				tg.pc = cRun
				add(fmt.Sprintf("g%d: a cycle ended, unlocks gc_mu", i), t)
				continue
			}
			if s.fix && g.locks > 0 {
				panic("a cycle starts with R held")
			}
			if s.rtBusy(i) {
				continue // the first stop waits until no M counts R
			}
			t.cycle = true
			t.enter(i)
			tg.pc = cMark
			add(fmt.Sprintf("g%d first stop: the cycle begins; marks in a syscall", i), t)
		case cMark:
			tg.pc = cMarkExit
			add(fmt.Sprintf("g%d mark done", i), t)
		case cMarkExit:
			tg.pc = cStop2
			if t.exit(i) {
				add(fmt.Sprintf("g%d exitsyscall with P%d", i, tg.p), t)
			} else {
				add(fmt.Sprintf("g%d exitsyscall: no P, queued", i), t)
			}
		case cStop2:
			if s.rtBusy(i) {
				continue // the second stop waits until no M counts R
			}
			t.cycle = false
			t.numgc++
			if s.bg {
				t.enter(i)
				tg.pc = cSweep
				add(fmt.Sprintf("g%d second stop: the cycle ends; sweeps in a syscall holding gc_mu", i), t)
				continue
			}
			t.mu = -1
			tg.pc = cRun
			add(fmt.Sprintf("g%d second stop: the cycle ends, unlocks gc_mu", i), t)
		}
	}
	// a queued goroutine takes an idle P (startm)
	for i := range s.gs {
		if !s.gs[i].queued {
			continue
		}
		if p := s.idleP(); p >= 0 {
			t := s.clone()
			t.owner[p], t.gs[i].p, t.gs[i].queued = i, p, false
			add(fmt.Sprintf("g%d gets idle P%d", i, p), t)
		}
	}
	// sysmon: retake a P in a syscall, hand it off (handoffp)
	for p := range s.owner {
		if !s.sys[p] {
			continue
		}
		t := s.clone()
		if o := t.owner[p]; o >= 0 {
			t.gs[o].p = -1
		}
		t.owner[p], t.sys[p] = -1, false
		for j := range t.gs {
			if t.gs[j].queued {
				t.owner[p], t.gs[j].p, t.gs[j].queued = j, p, false
				break
			}
		}
		add(fmt.Sprintf("sysmon retakes P%d", p), t)
	}
	if s.fix {
		for i, g := range s.gs {
			if (g.pc == cMuWait || g.pc == cMark || g.pc == cSweep) && g.locks > 0 {
				panic(fmt.Sprintf("g%d waits for a cycle with R held", i))
			}
		}
	}
	return out
}

func (s *cstate) final() bool {
	for _, g := range s.gs {
		if g.pc != cDone {
			return false
		}
	}
	return true
}

type move2 struct {
	label string
	s     *cstate
}

// gcCheck explores every state; a shortest trace to a state from which the end is not
// reachable, or nil.
func gcCheck(s0 *cstate) ([]string, int) {
	type node struct {
		s             *cstate
		parent, label string
	}
	nodes := map[string]*node{s0.key(): {s: s0}}
	succ := map[string][]string{}
	order := []string{s0.key()}
	for q := 0; q < len(order); q++ {
		k := order[q]
		for _, m := range nodes[k].s.moves() {
			mk := m.s.key()
			succ[k] = append(succ[k], mk)
			if _, ok := nodes[mk]; !ok {
				nodes[mk] = &node{s: m.s, parent: k, label: m.label}
				order = append(order, mk)
			}
		}
	}
	pred := map[string][]string{}
	for k, ss := range succ {
		for _, x := range ss {
			pred[x] = append(pred[x], k)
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

// newGC: nps Ps, the first goroutines hold them, the rest wait on the global run queue
func newGC(nps int, fix bool, scripts ...string) *cstate {
	s := &cstate{r: -1, mu: -1, fix: fix}
	for p := 0; p < nps; p++ {
		s.owner = append(s.owner, -1)
		s.sys = append(s.sys, false)
	}
	for i, sc := range scripts {
		g := cg{script: sc, p: -1}
		if i < nps {
			g.p = i
			s.owner[i] = i
		} else {
			g.queued = true
		}
		s.gs = append(s.gs, g)
	}
	return s
}

var gcScripts = []struct {
	nps     int
	scripts []string
}{
	{2, []string{"a", "LaU", "LU", "LU"}},
	{2, []string{"LaU", "LU", "LU"}},
	{1, []string{"a", "LaU", "LU"}},
	{2, []string{"a", "a", "LaU", "LU"}},
	{3, []string{"a", "LaU", "LU", "LU", "LU"}},
	{2, []string{"aLaU", "LaU", "LU"}},
}

// Before e4a12d87 an M that holds R waits for the cycle on gc_mu (or runs one) and the Ms that
// sleep on R keep every P: the collector cannot leave its mark.
func TestGCConcLockBeforeE4a12d87(t *testing.T) {
	for _, c := range gcScripts {
		trace, n := gcCheck(newGC(c.nps, false, c.scripts...))
		t.Logf("%d Ps %v: %d states", c.nps, c.scripts, n)
		if trace != nil {
			t.Logf("deadlock:\n  %s", strings.Join(trace, "\n  "))
			return
		}
	}
	t.Fatal("the deadlock of e4a12d87 is no longer found: update the model to the runtime")
}

// With e4a12d87 no state is stuck, and no M waits for or runs a cycle with R held. Also with
// the stop rule of rt_lock's count (rtfix), where a stop waits for the holder and sleepers of R.
func TestGCConcLockFixed(t *testing.T) {
	for _, rtfix := range []bool{false, true} {
		for _, c := range gcScripts {
			s := newGC(c.nps, true, c.scripts...)
			s.rtfix = rtfix
			trace, n := gcCheck(s)
			t.Logf("rtfix %v, %d Ps %v: %d states", rtfix, c.nps, c.scripts, n)
			if trace != nil {
				t.Errorf("rtfix %v, %d Ps %v: stuck after:\n  %s", rtfix, c.nps, c.scripts, strings.Join(trace, "\n  "))
			}
		}
	}
}

// The deferred sweep: no state is stuck, with and without the stop rule of rt_lock's count.
// The sweeper holds gc_mu with its P free, and unlocks gc_mu before it needs a P again.
func TestGCConcBgSweep(t *testing.T) {
	for _, rtfix := range []bool{false, true} {
		for _, c := range gcScripts {
			s := newGC(c.nps, true, c.scripts...)
			s.rtfix = rtfix
			s.bg = true
			trace, n := gcCheck(s)
			t.Logf("rtfix %v, %d Ps %v: %d states", rtfix, c.nps, c.scripts, n)
			if trace != nil {
				t.Errorf("rtfix %v, %d Ps %v: stuck after:\n  %s", rtfix, c.nps, c.scripts, strings.Join(trace, "\n  "))
			}
		}
	}
}
