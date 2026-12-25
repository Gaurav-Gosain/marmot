package model

// timer1p: one P, a ticker and a one-shot at once (testify's Eventually at GOMAXPROCS=1), as
// read against the code at 3209a1c6: timer.c timers_check, timerproc, rt_timer_reset; time.go
// timerFire (seq, the ticker's re-arm with its catch-up, sendTime); sched.c sched_timer_added
// (the timer M's wake, the in_park and timer goroutine exceptions), findrunnable (the timer
// check at its top, the release of the P, the idle loop with its due branch and the timer M's
// sleep), mremove. An M that sleeps without a timeout can also be woken by others at any time
// (a syscall exit, netpoll, the scheduler starting it), and then takes the P if it is idle. Two Ms share the one P; a goroutine runs from one scheduling point to the
// next as one step (with one P and no preemption nothing else runs meanwhile). Time is a
// clock of milliseconds up to a horizon; the ticker has a period of 1 ms, the one-shot is due
// at 4 ms. G waits in a select for the one-shot's channel and the ticker's.
//
// Checked: from every reachable state, every timer that is due can still leave the heap (fire),
// and G can still receive the one-shot; and a due timer never waits, with the P idle, for an M
// whose sleep ends later (it would fire late). Mutant: no timer check at findrunnable's top
// loses the timers. The timer M's wake for an earlier timer is not exercised here: in this
// workload no goroutine adds a timer earlier than the timer M's deadline (the ticker is re-armed
// only after the timer M woke for it); timer_test.go models that add path.

// Re-read at 9c608f07 (findrunnable): the change is in the retired-P path (GOMAXPROCS shrank,
// 1eafe4b0); one P that is never retired does not reach it.

// Re-read for the deadline read under tlock (rt_timer_reset): the reset passes
// sched_timer_added its when argument, the deadline its critical section set, as the model's
// reset does; timerq_test.go checks that value with the late read of t->when as a mutant.

// Re-read for the timer wake change (timers_check, timerproc): the new flags only decide whether
// a readied goroutine wakes another P; with one P, none is idle either way.

import (
	"fmt"
	"testing"
)

const (
	t1Run   = iota // has the P, at findrunnable's top
	t1Sleep        // in the stop loop's notetsleep (until: the timer M's deadline, -1 none)
	t1Woken        // woken without a P (timed out, or by sched_timer_added)
)

const t1Never = 127

type t1M struct {
	st    uint8
	until int8 // timer_until when this M is the timer M, else -1
}

type t1State struct {
	now          int8
	when         [2]int8 // 0: the one-shot D, 1: the ticker T; t1Never off the heap
	fq           [2]int8 // the fire queue (timer ids), fqn entries
	fqn          uint8
	tpParked     bool // timer_g_parked
	tpRunnable   bool
	gWaiting     bool // G parked in its select
	gRunnable    bool
	gDone        bool
	dc, tc       uint8 // values buffered in D.C and T.C (buffer 1)
	pOwner       int8  // the M holding the P, -1 idle
	m            [2]t1M
	timerM       int8 // sched.timer_m
	fired        [2]uint8
}

type t1Cfg struct {
	horizon       int8
	noTmWake      bool // mutant: sched_timer_added does not wake the timer M
	stopNoRecheck bool // mutant: the M with the P does not check timers at findrunnable's top
}

func (s *t1State) next() int8 {
	n := int8(t1Never)
	for _, w := range s.when {
		if w < n {
			n = w
		}
	}
	return n
}

// timers_check: every due timer to the fire queue, in deadline order; timerproc readied
func (s *t1State) timersCheck() {
	for {
		k := -1
		for i, w := range s.when {
			if w <= s.now && (k < 0 || w < s.when[k]) {
				k = i
			}
		}
		if k < 0 {
			break
		}
		s.when[k] = t1Never
		s.fq[s.fqn] = int8(k)
		s.fqn++
		s.fired[k]++
		if s.tpParked {
			s.tpParked = false
			s.tpRunnable = true
		}
	}
}

// sched_timer_added after an arming that is the heap's first, from the M holding the P
func (c *t1Cfg) timerAdded(s *t1State, when int8, timerG bool, self int) {
	if tm := s.timerM; tm >= 0 && !c.noTmWake && when < s.m[tm].until {
		s.m[tm].st, s.m[tm].until = t1Woken, -1 // mremove, notewakeup
		s.timerM = -1
		return
	}
	// self: the timer goroutine re-arming 1 ms or more ahead (or this M parking with
	// nothing else to run): no wakep. Otherwise wakep, which finds no idle P (this M holds it).
	_, _ = timerG, self
}

func (c *t1Cfg) moves(s t1State) []t1State {
	var out []t1State
	if s.now < c.horizon {
		n := s
		n.now++
		out = append(out, n)
	}
	for mi := range s.m {
		me := int8(mi)
		m := s.m[mi]
		switch m.st {
		case t1Run:
			if s.pOwner != me {
				break
			}
			n := s
			if !c.stopNoRecheck && n.next() <= n.now {
				n.timersCheck()
			}
			switch {
			case n.tpRunnable: // timerproc: run the fire queue, then park
				n.tpRunnable = false
				for n.fqn > 0 {
					k := n.fq[0]
					n.fq[0], n.fq[1] = n.fq[1], 0
					n.fqn--
					if k == 1 { // the ticker: timerFire re-arms it (catch-up: next >= now)
						next := n.now + 1
						n.when[1] = next
						if n.next() == next {
							c.timerAdded(&n, next, true, 0)
						}
						if n.tc == 0 {
							n.tc = 1
						}
					} else if n.dc == 0 {
						n.dc = 1
					}
					if n.gWaiting { // sendTime's notifyOne readies G
						n.gWaiting, n.gRunnable = false, true
					}
				}
				n.tpParked = true
				out = append(out, n)
			case n.gRunnable: // G's select: the one-shot wins when it is there
				n.gRunnable = false
				if n.dc > 0 {
					n.dc = 0
					n.gDone = true
				} else {
					n.tc = 0
					n.gWaiting = true
				}
				out = append(out, n)
			default: // nothing to run: release the P, then the stop loop
				n.pOwner = -1
				c.stop(&n, me)
				out = append(out, n)
			}
		case t1Sleep:
			if m.until < 0 && s.timerM != me { // woken by others (syscall exit, netpoll, startm)
				n := s
				n.m[mi].st = t1Woken
				out = append(out, n)
			}
			if m.until >= 0 && s.now >= m.until { // timed out: mremove
				n := s
				n.m[mi].st, n.m[mi].until = t1Woken, -1
				if n.timerM == me {
					n.timerM = -1
				}
				out = append(out, n)
			}
		case t1Woken: // woken without a P: take an idle one, else the stop loop again
			n := s
			if n.pOwner < 0 {
				n.pOwner = me
				n.m[mi].st = t1Run
			} else {
				c.stop(&n, me)
			}
			out = append(out, n)
		}
	}
	return out
}

// the stop loop, from its top, for M me without a P
func (c *t1Cfg) stop(n *t1State, me int8) {
	next := n.next()
	if next != t1Never && next <= n.now {
		if n.pOwner < 0 {
			n.pOwner = me
			n.m[me].st = t1Run
			return
		}
		// due, no idle P: the Ps check timers when they next schedule; sleep without a timeout
		n.m[me].st, n.m[me].until = t1Sleep, -1
		return
	}
	if next != t1Never && n.timerM < 0 {
		n.timerM = me
		n.m[me].st, n.m[me].until = t1Sleep, next
		return
	}
	n.m[me].st, n.m[me].until = t1Sleep, -1
}

func (c *t1Cfg) start() t1State {
	s := t1State{when: [2]int8{4, 1}, pOwner: 0, timerM: -1, gWaiting: true, tpParked: true}
	s.m[0] = t1M{st: t1Run, until: -1}
	s.m[1] = t1M{st: t1Sleep, until: -1}
	return s
}

// check: every reachable state can reach a state where G is done and no due timer is left
func (c *t1Cfg) check() (int, string) {
	s0 := c.start()
	seen := map[t1State]bool{s0: true}
	order := []t1State{s0}
	succ := map[t1State][]t1State{}
	for i := 0; i < len(order); i++ {
		s := order[i]
		for _, n := range c.moves(s) {
			succ[s] = append(succ[s], n)
			if !seen[n] {
				seen[n] = true
				order = append(order, n)
			}
		}
	}
	good := map[t1State]bool{}
	for _, s := range order {
		if s.gDone && s.next() > s.now && s.fqn == 0 {
			good[s] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, s := range order {
			if good[s] {
				continue
			}
			for _, n := range succ[s] {
				if good[n] {
					good[s], changed = true, true
					break
				}
			}
		}
	}
	for _, s := range order {
		if !good[s] {
			return len(order), fmt.Sprintf("stuck: %+v", s)
		}
		if bad := timely(s); bad != "" {
			return len(order), bad
		}
	}
	return len(order), ""
}

// timely: a due timer with the P idle has an M that runs now or wakes now (awake, or a
// sleep whose deadline has passed); otherwise it waits for a later deadline, firing late
func timely(s t1State) string {
	if s.next() > s.now || s.pOwner >= 0 {
		return ""
	}
	for _, m := range s.m {
		if m.st != t1Sleep || m.until >= 0 && m.until <= s.now {
			return ""
		}
	}
	return fmt.Sprintf("a due timer waits for a later deadline (late): %+v", s)
}

func TestTimer1P(t *testing.T) {
	for _, h := range []int8{5, 6, 8} {
		c := &t1Cfg{horizon: h}
		n, bad := c.check()
		if bad != "" {
			t.Errorf("horizon %d: %s", h, bad)
			continue
		}
		t.Logf("horizon %d ms: %d states, the one-shot and every due tick can always fire", h, n)
	}
}

func TestTimer1PMutants(t *testing.T) {
	for _, c := range []struct {
		cfg  t1Cfg
		what string
	}{
		{t1Cfg{horizon: 6, stopNoRecheck: true}, "no timer check at findrunnable's top"},
	} {
		_, bad := c.cfg.check()
		if bad == "" {
			t.Errorf("%s: not caught", c.what)
			continue
		}
		t.Logf("%s: %s", c.what, bad)
	}
}
