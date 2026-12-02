package ssacheck

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const regionSrc = `package p

type node struct {
	next *node
	v    int
}

var g *node

func mk(v int) *node {
	a := &node{v: v}
	a.next = &node{v: v + 1}
	return a
}

func leaky(v int) *node {
	a := &node{v: v}
	g = a
	return a
}

func sum(n *node) int { return n.v + n.next.v }

func keep(n *node) int { g = n.next; return 0 }

func good() int { n := mk(1); return sum(n) }

func late() int { n := mk(1); s := sum(n); return s + n.v }

func kept() int { n := mk(1); return keep(n) }

func notClone() int { n := leaky(1); return sum(n) }

func walk(n *node) int {
	if n == nil {
		return 0
	}
	return n.v + walk(n.next)
}

func walkKeep(n *node) int {
	if n == nil {
		return 0
	}
	if n.v > 5 {
		g = n
	}
	return walkKeep(n.next)
}

func (n *node) bump() { n.v++ }

func mkBumped(v int) *node {
	a := &node{v: v}
	a.bump()
	return a
}

func bumped() int { n := mkBumped(1); return sum(n) }

func walked() int { n := mk(1); return walk(n) }

func walkKept() int { n := mk(1); return walkKeep(n) }
`

// The compiler's rule disabled: the call of the constructor is a region call whose region
// is freed after the call of sum (or keep), whatever the uses.
func TestRegionCalls(t *testing.T) {
	pkg := buildSSA(t, regionSrc)
	env := &Env{Summaries: true, XPkg: true, Ext: true, Devirt1: true, CtorSlot: true,
		BodyLinks: func(*ssa.Function) bool { return true }}
	for _, c := range []struct {
		fn, why string // why: "" accepts
	}{
		{"good", ""},
		{"late", "after the region is freed"},
		{"kept", "escape deeply"},
		{"notClone", "not region cloneable"},
		{"bumped", ""},                // a method call with no results in the constructor
		{"walked", ""},                // a recursive walk: the least fixpoint
		{"walkKept", "escape deeply"}, // the walk keeps a node on one branch
	} {
		fn := pkg.Func(c.fn)
		var pl RegionPlan
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				x, ok := in.(*ssa.Call)
				if !ok || x.Call.StaticCallee() == nil {
					continue
				}
				switch x.Call.StaticCallee().Name() {
				case "mk", "leaky", "mkBumped":
					pl.Call = x
				case "sum", "keep", "walk", "walkKeep":
					pl.Last = x
				}
			}
		}
		if pl.Call == nil || pl.Last == nil {
			t.Fatalf("%s: no plan", c.fn)
		}
		n, bad := RegionCalls(fn, []RegionPlan{pl}, env)
		if n != 1 {
			t.Fatalf("%s: %d checked", c.fn, n)
		}
		switch {
		case c.why == "" && len(bad) > 0:
			t.Errorf("%s: rejected: %v", c.fn, bad)
		case c.why != "" && (len(bad) == 0 || !strings.Contains(bad[0], c.why)):
			t.Errorf("%s: want a reject with %q, got %v", c.fn, c.why, bad)
		}
	}
}
