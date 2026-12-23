package ssacheck

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const mapLitSrc = `package p

var g = 1

func dyn() int { return g }

func sink(...map[string]int) {}

func lits() {
	a := map[string]int{"a": 1, "b": 2, "c": 3}
	b := map[string]int{"a": dyn(), "b": 2, "c": 3}
	d := map[string]int{"a": 1, "b": dyn(), "c": 3}
	d["a"] = 9
	e := map[string]int{"a": 1, "b": 2}
	_ = e["a"]
	e["c"] = 3
	sink(a, b, d, e)
}
`

// mapUpdates returns the MakeMaps of fn in order, each with its MapUpdates in order.
func mapUpdates(fn *ssa.Function) ([]*ssa.MakeMap, map[*ssa.MakeMap][]*ssa.MapUpdate) {
	var maps []*ssa.MakeMap
	ups := map[*ssa.MakeMap][]*ssa.MapUpdate{}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			switch x := in.(type) {
			case *ssa.MakeMap:
				maps = append(maps, x)
			case *ssa.MapUpdate:
				if mm, ok := x.Map.(*ssa.MakeMap); ok {
					ups[mm] = append(ups[mm], x)
				}
			}
		}
	}
	return maps, ups
}

func TestMapLits(t *testing.T) {
	pkg := buildSSA(t, mapLitSrc)
	maps, ups := mapUpdates(pkg.Func("lits"))
	if len(maps) != 4 {
		t.Fatalf("%d map literals, want 4", len(maps))
	}
	a, b, d, e := maps[0], maps[1], maps[2], maps[3]
	pick := func(m *ssa.MakeMap, idx ...int) MapLit {
		l := MapLit{Map: m}
		for _, i := range idx {
			l.Folded = append(l.Folded, ups[m][i])
		}
		return l
	}
	for _, c := range []struct {
		name string
		lit  MapLit
		want string // "" accepts, else a part of the reason
	}{
		{"all constant", pick(a, 0, 1, 2), ""},
		{"a prefix", pick(a, 0, 1), ""},
		{"constant keys, a run-time value left out", pick(b, 1, 2), ""},
		{"a run-time value folds", pick(b, 0, 1, 2), "is not static"},
		{"out of order", pick(a, 1, 0), "out of order"},
		{"a later update of the same key", pick(d, 0, 2), "repeats a key"},
		{"after a read of the map", pick(e, 0, 1, 2), "after a use of the map"},
		{"another map", MapLit{Map: a, Folded: ups[b][1:]}, "does not write the map"},
		{"nothing", MapLit{Map: a}, "folds no update"},
	} {
		n, bad := MapLits([]MapLit{c.lit}, nil, nil)
		if n != 1 {
			t.Errorf("%s: checked %d literals, want 1", c.name, n)
		}
		switch {
		case c.want == "" && len(bad) > 0:
			t.Errorf("%s: rejected: %v", c.name, bad)
		case c.want != "" && (len(bad) != 1 || !strings.Contains(bad[0], c.want)):
			t.Errorf("%s: got %v, want a reject with %q", c.name, bad, c.want)
		}
	}
}

// A load of a package variable is static only when the static load checker has it.
func TestMapLitStaticLoad(t *testing.T) {
	pkg := buildSSA(t, `package p

var C = 7

func f() map[string]int { return map[string]int{"a": C, "b": 2} }
`)
	maps, ups := mapUpdates(pkg.Func("f"))
	lit := MapLit{Map: maps[0], Folded: ups[maps[0]]}
	if _, bad := MapLits([]MapLit{lit}, nil, nil); len(bad) != 1 || !strings.Contains(bad[0], "is not static") {
		t.Errorf("a load that no checker accepted folds: %v", bad)
	}
	yes := func(*ssa.UnOp) bool { return true }
	if _, bad := MapLits([]MapLit{lit}, yes, nil); len(bad) > 0 {
		t.Errorf("a checked static load is rejected: %v", bad)
	}
}

// An allocation in this function is not proof that its contents are static.
func TestMapLitNeedsStaticImage(t *testing.T) {
	pkg := buildSSA(t, `package p
 func slice(x int) map[int][]int {
  a := [1]int{x}
  return map[int][]int{0: a[:]}
 }
 func pointer(x int) map[int]*int {
  return map[int]*int{0: &x}
 }
 func local(x int) map[int][1]int {
  return map[int][1]int{0: {x}}
 }
 func boxed(x int) map[int]any {
  return map[int]any{0: &x}
 }
 `)
	for _, name := range []string{"slice", "pointer", "local", "boxed"} {
		maps, ups := mapUpdates(pkg.Func(name))
		lit := MapLit{Map: maps[0], Folded: ups[maps[0]]}
		if _, bad := MapLits([]MapLit{lit}, nil, nil); len(bad) != 1 || !strings.Contains(bad[0], "is not static") {
			t.Errorf("%s: expected rejection without a static image, got %v", name, bad)
		}
	}
}

func TestMapLitStaticImage(t *testing.T) {
	pkg := buildSSA(t, `package p
 func f() map[int][]int {
  a := [1]int{42}
  return map[int][]int{0: a[:]}
 }`)
	maps, ups := mapUpdates(pkg.Func("f"))
	lit := MapLit{Map: maps[0], Folded: ups[maps[0]]}
	backing := lit.Folded[0].Value.(*ssa.Slice).X
	image := func(a *ssa.Alloc) bool { return a == backing }
	if _, bad := MapLits([]MapLit{lit}, nil, image); len(bad) != 0 {
		t.Fatalf("rejected the checked backing array: %v", bad)
	}
}
