package main

import (
	"fmt"
	"time"
)

// Evaluation order runs a load of a variable after the calls of the same
// expression, with the loads that lead to it. An object built in the caller's
// frame must keep its pointers until then: f.d in f.d.ready(clock()) is read
// after clock, and f.leader with it.

type daemon struct{ name string }

func (d *daemon) ready(t time.Time) bool { return d.name == "d" && !t.IsZero() }

type leader struct {
	d *daemon
	n int
}

type fixture struct {
	*leader
	nonce string
	at    []int
}

func newFixture(name string) *fixture {
	return &fixture{leader: &leader{d: &daemon{name}, n: 7}, nonce: name + "!", at: []int{4, 5, 6}}
}

//go:noinline
func clock() time.Time { return time.Now() }

//go:noinline
func one() int { return 1 }

//go:noinline
func add(a, b int) int { return a + b }

//go:noinline
func method() bool {
	f := newFixture("d")
	if !f.d.ready(clock()) {
		return false
	}
	return f.d.ready(clock().Add(time.Minute))
}

//go:noinline
func argument() int {
	f := newFixture("d")
	return add(f.n, one()) + add(f.leader.n, one())
}

//go:noinline
func indexed() int {
	f := newFixture("d")
	return add(f.at[2], one())
}

type entry struct {
	s string
	n int
}

//go:noinline
func element() entry {
	f := newFixture("d")
	return entry{f.nonce, one()}
}

//go:noinline
func pointer() *entry {
	f := newFixture("d")
	return &entry{f.d.name, add(f.n, one())}
}

//go:noinline
func list() []string {
	f := newFixture("d")
	return []string{f.nonce, fmt.Sprint(one()), f.d.name, fmt.Sprint(one())}
}

func main() {
	fmt.Println(method(), argument(), indexed())
	fmt.Println(element(), *pointer(), list())
}
