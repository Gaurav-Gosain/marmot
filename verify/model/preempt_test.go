package model

// preempt: asynchronous preemption against the concurrent GC's card rules (runtime/core
// preempt.c preempt_signal, preempt_sysmon, rt_preempt_park; sched.c sched_any_async_parked,
// sched_any_sigstop; signal.c sigurg; gc.c gc_collect_body), as read against the code at
// bf9796f1 (MARMOT_ASYNCPREEMPT=1, MARMOT_GC_CONC=1).
//
// The rule at stake (codegen cardDone): after a store marks an object's card, later stores
// into that object skip the card until the next call. That is sound only if the GC phase
// changes at calls: the first stop of a concurrent cycle clears every card, so a goroutine
// that is stopped between such a mark and a later store that skips the card, across that
// stop, makes a store the mark never sees. The code keeps the rule so: marking starts concurrently only when
// no thread is stopped by signal between calls (sched_any_sigstop, retried three times, then a
// cycle with the world stopped), and no goroutine is parked by asynchronous preemption
// (sched_any_async_parked, else a cycle with the world stopped).
//
// Goroutines run their code: m (a store that marks the card and starts skipping), s (a store
// that skips the card), c (a call: no skipping after it; a scheduling point, where a stop of
// the world takes it). c is every point where the frontend drops its barrier caches
// (internal/codegen mayCall: an llvm.call, and each go dialect op outside goNoCall, since the
// backend lowers those to runtime calls). A goroutine may park or yield only inside a c: in a
// blocking runtime call, or in rt_gosched from the allocation slow path (preempt_kept, which
// runs only inside an allocation call and consumes the request that refuse leaves). A yield anywhere else would need its own move here. Asynchronous preemption: while no stop waits (preempt_sysmon and the
// why == 1 test of sigurg), the handler sends a running goroutine into the stub; the stub
// saves its registers and parks it (g->async_parked set before rt_gosched, cleared after it
// returns); resumed, the stub restores the registers and returns to the same point, still
// skipping. A stop of the world stops a running goroutine at its next call, or by signal at
// any other point (the stub and its restore included); a goroutine still in rt_gosched's return
// path may stop either way. The GC runs cycles: the first stop with the retry and the two
// checks, a concurrent mark, and the second stop.
//
// Checked: no store that skips the card while a concurrent mark runs relies on a card mark
// made before that cycle's first stop. Mutants: without the async_parked check, and without
// the signal stop check, the lost store is found.

// Re-read at 9c608f07 (gc_collect_body, preempt_sysmon): gc_collect_body as in stw_test.go
// (a pinned M starts no cycle; the pool cleanup runs at the first stop, before the cards are
// cleared, and is no goroutine code that skips a card). preempt_sysmon sets up the pc table
// before its first request and sends none if that fails (8b1c550b): a request not sent, a run
// the model already has.

// Re-read for the rt_mutex count (pins of preempt_signal, preempt_kept, refuse, sigurg,
// gc_collect_body): each refuses an M with m->rtlocks > 0 as one with m->locks > 0. The goroutines
// here hold no rt_mutex in user code, and a refusal is a preemption or a signal stop not taken,
// runs the model already has; gc_collect_body starts no cycle there, a cycle not started.

// Re-read for the finalizer order change (gc_collect_body): as in gcconc_test.go, only the
// finalizer marking moved, inside the mark phase; no stop or card step changed.

// Re-read for the atomic m->thread (preempt_sysmon): the M's thread is now loaded once,
// atomically (m_thread), and an M without one gets no request, as before: a request not sent, a run
// the model already has. The allp slot it reads is atomic too; the model has a fixed set of Ps.

// Re-read for the deferred sweep (gc_collect_body): the first stop, its signal-stop retries and
// the fallback for an asynchronously parked goroutine are unchanged; the sweep after the
// second stop has no stop of its own.

import (
	"fmt"
	"strings"
	"testing"
)

const (
	prRun      = iota // user code
	prStub            // in the stub, before rt_preempt_park
	prParked          // async_parked, in the run queue
	prResuming        // rt_gosched returned, async_parked still set
	prRestore         // async_parked clear, the stub restores the registers
	prSigStop         // stopped by signal (stop_sig), resumes at ret
	prSafeStop        // stopped at a scheduling point, resumes at ret
)

const (
	pgIdle  = iota
	pgStop1           // first stop: gcwaiting, waiting for the world to stop
	pgRetry           // world started again after a signal stop, the stop is retried
	pgMark            // concurrent mark
	pgStop2           // second stop
	pgStopF           // a cycle that marks with the world stopped
)

const prMaxG = 3

type prG struct {
	st, ret uint8
	skip    bool  // stores skip the card (after an m, until a call)
	cardE   uint8 // the card epoch of the m that started skipping
}

type prState struct {
	g          [prMaxG]prG
	gc         uint8
	tries      uint8
	gcwaiting  bool
	marking    bool
	epoch      uint8 // cards cleared at each concurrent first stop
	cycles     uint8
}

type prRunCfg struct {
	ng, cycles        int
	noAsyncCheck      bool // mutant: no sched_any_async_parked
	noSigstopCheck    bool // mutant: no sched_any_sigstop
}

func (c *prRunCfg) holdsP(g prG) bool {
	return g.st == prRun || g.st == prStub || g.st == prResuming || g.st == prRestore
}

func (c *prRunCfg) stopped(s *prState) bool {
	for i := 0; i < c.ng; i++ {
		if c.holdsP(s.g[i]) {
			return false
		}
	}
	return true
}

// start_the_world: goroutines stopped by signal or at a scheduling point go on
func (c *prRunCfg) startWorld(s *prState) {
	s.gcwaiting = false
	for i := 0; i < c.ng; i++ {
		if g := &s.g[i]; g.st == prSigStop || g.st == prSafeStop {
			g.st = g.ret
		}
	}
}

type prMove struct {
	s        prState
	err, why string
}

func (c *prRunCfg) moves(s prState) []prMove {
	var out []prMove
	add := func(n prState, err, why string) { out = append(out, prMove{n, err, why}) }
	for i := 0; i < c.ng; i++ {
		g := s.g[i]
		at := func(f func(n *prState, g *prG) string, why string) {
			n := s
			e := f(&n, &n.g[i])
			add(n, e, fmt.Sprintf("G%d %s", i, why))
		}
		sigstop := func() {
			if s.gcwaiting {
				at(func(n *prState, g *prG) string { g.ret, g.st = g.st, prSigStop; return "" }, "stopped by signal")
			}
		}
		switch g.st {
		case prRun:
			at(func(n *prState, g *prG) string { g.skip, g.cardE = true, n.epoch; return "" }, "store, card marked")
			if g.skip {
				at(func(n *prState, g *prG) string {
					if n.marking && g.cardE != n.epoch {
						return fmt.Sprintf("a store skips the card during the mark of cycle %d, but the card was marked before its first stop cleared the cards", n.epoch)
					}
					return ""
				}, "store, card skipped")
			}
			at(func(n *prState, g *prG) string {
				g.skip = false
				if n.gcwaiting {
					g.ret, g.st = prRun, prSafeStop
				}
				return ""
			}, "call")
			if !s.gcwaiting {
				at(func(n *prState, g *prG) string { g.st = prStub; return "" }, "preempted (handler)")
			}
			sigstop()
		case prStub: // rt_preempt_park: async_parked, then rt_gosched (the M stops there if a stop waits)
			at(func(n *prState, g *prG) string { g.st = prParked; return "" }, "parked by the stub")
			sigstop()
		case prParked:
			if !s.gcwaiting {
				at(func(n *prState, g *prG) string { g.st = prResuming; return "" }, "resumed")
			}
		case prResuming:
			at(func(n *prState, g *prG) string { g.st = prRestore; return "" }, "async_parked cleared")
			sigstop()
			if s.gcwaiting {
				at(func(n *prState, g *prG) string { g.ret, g.st = prResuming, prSafeStop; return "" }, "stopped in rt_gosched")
			}
		case prRestore:
			at(func(n *prState, g *prG) string { g.st = prRun; return "" }, "registers restored")
			sigstop()
		}
	}
	gcStep := func(f func(n *prState), why string) {
		n := s
		f(&n)
		add(n, "", "GC "+why)
	}
	switch s.gc {
	case pgIdle:
		if int(s.cycles) < c.cycles {
			gcStep(func(n *prState) { n.gc, n.gcwaiting, n.tries = pgStop1, true, 0 }, "first stop begins")
		}
	case pgRetry:
		gcStep(func(n *prState) { n.gc, n.gcwaiting = pgStop1, true }, "first stop retried")
	case pgStop1:
		if !c.stopped(&s) {
			break
		}
		sig, parked := false, false
		for i := 0; i < c.ng; i++ {
			sig = sig || s.g[i].st == prSigStop
			parked = parked || s.g[i].st == prParked || s.g[i].st == prResuming ||
				s.g[i].st == prSafeStop && s.g[i].ret == prResuming
		}
		switch {
		case sig && !c.noSigstopCheck && s.tries < 3:
			gcStep(func(n *prState) { c.startWorld(n); n.tries++; n.gc = pgRetry }, "a thread is stopped by signal: retry")
		case sig && !c.noSigstopCheck:
			gcStep(func(n *prState) { c.startWorld(n); n.gc, n.gcwaiting = pgStopF, true }, "signal stops after 3 tries: world-stopped cycle")
		case parked && !c.noAsyncCheck:
			gcStep(func(n *prState) { c.startWorld(n); n.gc, n.gcwaiting = pgStopF, true }, "a goroutine is parked by preemption: world-stopped cycle")
		default:
			gcStep(func(n *prState) { n.epoch++; n.marking = true; c.startWorld(n); n.gc = pgMark }, "cards cleared, concurrent mark")
		}
	case pgMark:
		gcStep(func(n *prState) { n.gc, n.gcwaiting = pgStop2, true }, "second stop begins")
	case pgStop2, pgStopF:
		if c.stopped(&s) {
			gcStep(func(n *prState) { n.marking = false; c.startWorld(n); n.gc = pgIdle; n.cycles++ }, "mark done")
		}
	}
	return out
}

func (c *prRunCfg) explore() (int, string) {
	var s0 prState
	type node struct {
		parent *node
		why    string
	}
	seen := map[prState]*node{s0: {}}
	work := []prState{s0}
	for len(work) > 0 {
		s := work[0]
		work = work[1:]
		for _, m := range c.moves(s) {
			if m.err != "" {
				steps := []string{m.why}
				for n := seen[s]; n != nil && n.why != ""; n = n.parent {
					steps = append(steps, n.why)
				}
				for i, j := 0, len(steps)-1; i < j; i, j = i+1, j-1 {
					steps[i], steps[j] = steps[j], steps[i]
				}
				return len(seen), m.err + " after: " + strings.Join(steps, ", ")
			}
			if _, ok := seen[m.s]; !ok {
				seen[m.s] = &node{seen[s], m.why}
				work = append(work, m.s)
			}
		}
	}
	return len(seen), ""
}

func TestPreemptCards(t *testing.T) {
	for _, c := range []prRunCfg{{ng: 1, cycles: 2}, {ng: 2, cycles: 2}, {ng: 3, cycles: 1}} {
		n, bad := c.explore()
		if bad != "" {
			t.Errorf("%d goroutines, %d cycles: %s", c.ng, c.cycles, bad)
			continue
		}
		t.Logf("%d goroutines, %d cycles: %d states, no lost store", c.ng, c.cycles, n)
	}
}

func TestPreemptCardsMutants(t *testing.T) {
	for _, c := range []struct {
		cfg  prRunCfg
		what string
	}{
		{prRunCfg{ng: 1, cycles: 1, noAsyncCheck: true}, "without the async_parked check"},
		{prRunCfg{ng: 1, cycles: 1, noSigstopCheck: true}, "without the signal stop check"},
	} {
		_, bad := c.cfg.explore()
		if !strings.Contains(bad, "a store skips the card") {
			t.Errorf("%s: the lost store is not found (%q)", c.what, bad)
			continue
		}
		t.Logf("%s: %s", c.what, bad)
	}
}
