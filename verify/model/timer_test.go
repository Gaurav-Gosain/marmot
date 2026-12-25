package model

// timer: the timer wake path of runtime/core (timer.c timer_add, sched.c sched_timer_added,
// findrunnable: the timer check at its top and the stop loop that elects a timer M, wakep), as
// read against the code at e4a12d87. One M (M1) has given up its P and runs the stop loop; a
// goroutine G on another P adds the first timer. Time is abstract: the timer becomes due at
// any step after it is added.
//
// Rules of the code. Only an M with a P runs timers (the check at the top of findrunnable). In
// the stop loop an M without a P takes an idle P when the timer is due, else it becomes the
// timer M and sleeps until the deadline, else it sleeps without a timeout; woken, it takes an
// idle P and checks at the top, or loops. sched_timer_added wakes the timer M for an earlier
// timer; with no timer M it calls wakep, except when this M is about to park its goroutine
// with nothing else to run (it then waits for the timer itself). After the add, G either parks
// (its M runs findrunnable with its P) or runs on and never schedules again (the worst case:
// a goroutine without calls).
//
// Checked: from every reachable state some M can still run the timer. Mutants: no wakep when
// there is no timer M, and the wakep skip without the park condition, both lose the timer.

// Re-read for the deadline read under tlock (timer_add): timer_add passes sched_timer_added the
// deadline it read before the unlock. Here one timer is added once and nothing writes its
// deadline again, so the two reads agree; timerq_test.go checks the deadline a notify passes
// against a sleep that re-arms the timer, with the late read as a mutant.

// Re-read at 9c608f07 (findrunnable): the change is in the retired-P path (GOMAXPROCS shrank,
// 1eafe4b0), which this model does not reach.

import (
	"fmt"
	"testing"
)

const (
	tLock   = iota // stop loop under sched.lock: take an idle P if due, elect the timer M, or plain sleep
	tSleep         // notetsleep: until the deadline if timer M, else until woken
	tAwake         // woken: take an idle P and go to the top, or loop
	tTop           // findrunnable top with a P: run the timer if due, else give the P back
	tFired         // ran the timer
	tNone          // no such M (the spinner before wakep starts it)
	gStore         // G: timer_add, update_next
	gNotify        // G: sched_timer_added
	gPark          // G parked: its M runs findrunnable with its P
	gBusy          // G runs on and never schedules
)

type tmM struct {
	pc       int
	timer    bool // the timer M (sleeps until the deadline)
	notified bool
}

type tmstate struct {
	ms      [3]tmM // M1, the spinner, G's M after G parks
	g       int
	added   bool
	due     bool
	timerM  int // index of the timer M, -1 none
	idleP   int
	nmspin  int
	fired   bool
	noWakep bool // mutant: no wakep when there is no timer M
	selfAll bool // mutant: the wakep skip also when G runs on
}

func (s tmstate) moves() []tmstate {
	var out []tmstate
	for i := range s.ms {
		m := s.ms[i]
		t := s
		tm := &t.ms[i]
		switch m.pc {
		case tLock:
			switch {
			case s.added && s.due:
				if s.idleP > 0 {
					t.idleP--
					tm.pc = tTop
				} else {
					tm.pc = tSleep // no idle P: the Ps check timers when they schedule
				}
			case s.added && s.timerM < 0:
				t.timerM = i
				tm.timer = true
				tm.pc = tSleep
			default:
				tm.pc = tSleep
			}
			out = append(out, t)
		case tSleep:
			if m.notified || (m.timer && s.due) {
				tm.notified = false
				if m.timer {
					tm.timer = false
					t.timerM = -1
				}
				tm.pc = tAwake
				out = append(out, t)
			}
		case tAwake:
			if s.idleP > 0 {
				t.idleP--
				tm.pc = tTop
			} else {
				tm.pc = tLock
			}
			out = append(out, t)
		case tTop:
			if s.added && s.due {
				t.fired = true
				tm.pc = tFired
			} else {
				t.idleP++ // nothing to run: the P goes idle, the M enters the stop loop
				tm.pc = tLock
			}
			out = append(out, t)
		}
	}
	if s.added && !s.due {
		t := s
		t.due = true
		out = append(out, t)
	}
	switch s.g {
	case gStore:
		t := s
		t.added = true
		t.g = gNotify
		out = append(out, t)
	case gNotify:
		for _, park := range []bool{true, false} {
			t := s
			self := park || s.selfAll
			if s.timerM < 0 && !self && !s.noWakep {
				// wakep: an idle P and no spinning M start a spinner at the top
				if s.idleP > 0 && s.nmspin == 0 && s.ms[1].pc == tNone {
					t.idleP--
					t.nmspin = 1
					t.ms[1].pc = tTop
				}
			}
			if park {
				t.g = gPark
				t.ms[2].pc = tTop // G's M schedules with G's P
			} else {
				t.g = gBusy
			}
			out = append(out, t)
		}
	}
	return out
}

func timerRun(m1Start int, noWakep, selfAll bool) (int, string) {
	s0 := tmstate{g: gStore, timerM: -1, idleP: 1, noWakep: noWakep, selfAll: selfAll}
	s0.ms[0].pc = m1Start
	s0.ms[1].pc = tNone
	s0.ms[2].pc = tNone
	seen := map[tmstate]bool{}
	succ := map[tmstate][]tmstate{}
	stack := []tmstate{s0}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[s] {
			continue
		}
		seen[s] = true
		for _, n := range s.moves() {
			succ[s] = append(succ[s], n)
			stack = append(stack, n)
		}
	}
	good := map[tmstate]bool{}
	for changed := true; changed; {
		changed = false
		for s := range seen {
			if good[s] {
				continue
			}
			ok := s.fired
			for _, n := range succ[s] {
				ok = ok || good[n]
			}
			if ok {
				good[s] = true
				changed = true
			}
		}
	}
	for s := range seen {
		if !good[s] {
			return len(seen), fmt.Sprintf("the timer never fires from %+v", s)
		}
	}
	return len(seen), ""
}

func TestTimerWake(t *testing.T) {
	for _, start := range []int{tLock, tSleep} {
		n, err := timerRun(start, false, false)
		t.Logf("M1 starts at %d: %d states", start, n)
		if err != "" {
			t.Fatal(err)
		}
	}
}

func TestTimerMutantCaught(t *testing.T) {
	for _, c := range []struct {
		name             string
		noWakep, selfAll bool
	}{{"no wakep when there is no timer M", true, false}, {"the wakep skip without the park condition", false, true}} {
		if _, err := timerRun(tSleep, c.noWakep, c.selfAll); err == "" {
			t.Errorf("%s lost no timer", c.name)
		} else {
			t.Logf("%s: caught: %s", c.name, err)
		}
	}
}
