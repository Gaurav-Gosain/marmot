package ssacheck

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const frameSrc = `package p

type node struct {
	next *node
	v    int
}

type holder struct{ head *node }

var g *node

// fill puts a region object behind h only.
func fill(h *holder, v int) { n := &node{v: v}; n.next = &node{v: v + 1}; h.head = n }

// fillHeap stores a heap pointer it was given into a region object.
func fillHeap(h *holder, x *node) { h.head = &node{next: x} }

// fillLeak lets a region object out.
func fillLeak(h *holder) { n := &node{}; h.head = n; g = n }

func sum(h *holder) int { s := 0; for n := h.head; n != nil; n = n.next { s += n.v }; return s }

func good() int { var h holder; fill(&h, 1); fill(&h, 2); return sum(&h) }

// stale: the caller keeps a heap pointer in h, then fill runs in the frame region.
func stale() int { var h holder; h.head = g; fill(&h, 1); return sum(&h) }

func keeps() *node { var h holder; fill(&h, 1); return h.head }

func heapIn() int { var h holder; fillHeap(&h, g); return sum(&h) }

func leak() int { var h holder; fillLeak(&h); return sum(&h) }
`

// The compiler's rule disabled: every call of a fill function is a frame region call for its
// first argument.
func TestFrameRegionCalls(t *testing.T) {
	pkg := buildSSA(t, frameSrc)
	env := &Env{Summaries: true, XPkg: true, Ext: true, Devirt1: true, CtorSlot: true,
		BodyLinks: func(*ssa.Function) bool { return true }}
	for _, c := range []struct {
		fn, why string
	}{
		{"good", ""},
		{"stale", ""}, // fill overwrites h.head; the heap object is reached only from h
		{"keeps", "escapes deeply"},
		{"heapIn", "not a region pointer"},
		{"leak", "outside the region"},
	} {
		fn := pkg.Func(c.fn)
		var calls []FrameCall
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if x, ok := in.(*ssa.Call); ok && x.Call.StaticCallee() != nil && strings.HasPrefix(x.Call.StaticCallee().Name(), "fill") {
					calls = append(calls, FrameCall{Call: x, Arg: 0})
				}
			}
		}
		if len(calls) == 0 {
			t.Fatalf("%s: no call", c.fn)
		}
		stack := map[ssa.Value]bool{} // h: a stack decision Escape checks on its own
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				if a, ok := in.(*ssa.Alloc); ok {
					stack[a] = true
				}
			}
		}
		_, bad := FrameRegionCalls(fn, calls, stack, env)
		switch {
		case c.why == "" && len(bad) > 0:
			t.Errorf("%s: rejected: %v", c.fn, bad)
		case c.why != "" && (len(bad) == 0 || !strings.Contains(bad[0], c.why)):
			t.Errorf("%s: want a reject with %q, got %v", c.fn, c.why, bad)
		}
	}
}
