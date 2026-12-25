package ssacheck

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const mapFuseSrc = `package p

func inc(m map[string]int, k string) { m[k]++ }

func arith(m map[string]int, x, y int) {
	n := m["p"]
	d := x*y + 3
	m["p"] = n + d
}

func floatDiv(m map[int]float64, a, b float64) { m[1] += a / b }

func constKey(m map[int]int) {
	n := m[7]
	m[7] = n + 1
}

func iface(m map[string]int, x, y any) bool {
	n := m["k"]
	eq := x == y
	m["k"] = n + 1
	return eq
}

type pair struct {
	a int
	b any
}

func strct(m map[string]int, x, y pair) bool {
	n := m["s"]
	eq := x != y
	m["s"] = n + 1
	return eq
}

func arr(m map[string]int, x, y [2]any) bool {
	n := m["a"]
	eq := x == y
	m["a"] = n + 1
	return eq
}

func plainCmp(m map[string]int, x, y [2]int) bool {
	n := m["c"]
	eq := x == y
	m["c"] = n + 1
	return eq
}

func intDiv(m map[string]int, a, b int) {
	n := m["d"]
	q := a / b
	m["d"] = n + q
}

func signedShift(m map[string]int, a, s int) {
	n := m["s"]
	q := a << s
	m["s"] = n + q
}

func load(m map[string]int, p *int) {
	n := m["l"]
	q := *p
	m["l"] = n + q
}

func call(m map[string]int, f func() int) {
	n := m["f"]
	q := f()
	m["f"] = n + q
}

func otherKey(m map[string]int, k, j string) {
	n := m[k]
	m[j] = n + 1
}

func otherMap(m, o map[string]int) {
	n := m["k"]
	o["k"] = n + 1
}

func commaOk(m map[string]int) {
	n, _ := m["k"]
	m["k"] = n + 1
}

func otherBlock(m map[string]int, c bool) {
	n := m["k"]
	if c {
		n++
	}
	m["k"] = n
}

func opShift(m map[string]int, s int) { m["s"] <<= s }

func opDiv(m map[string]int, d int) { m["q"] /= d }

func opIfaceKey(m map[any]int, k any) { m[k] += 1 }

func twoIfaceKey(m map[any]int, k any) {
	n := m[k]
	m[k] = n + 1
}

func toString(m map[string]string, b byte) {
	n := m["b"]
	q := string(rune(b))
	m["b"] = n + q
}
`

// fusePair returns the first Lookup of fn and the last MapUpdate of fn.
func fusePair(fn *ssa.Function) MapFuse {
	var p MapFuse
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			switch x := in.(type) {
			case *ssa.Lookup:
				if p.Lookup == nil {
					p.Lookup = x
				}
			case *ssa.MapUpdate:
				p.Update = x
			}
		}
	}
	return p
}

func TestMapFuses(t *testing.T) {
	pkg := buildSSA(t, mapFuseSrc)
	for _, c := range []struct {
		fn   string
		two  bool   // the two-statement form is on
		want string // "" accepts, else a part of the reason
	}{
		{"inc", false, ""},
		{"floatDiv", false, ""},
		{"opIfaceKey", false, ""},
		{"opShift", false, ""},
		{"opDiv", false, "integer division"},
		{"opIfaceKey", true, ""},
		{"arith", false, "the two-statement form is off"},
		{"twoIfaceKey", true, "the key can hold an interface"},
		{"inc", true, ""},
		{"arith", true, ""},
		{"floatDiv", true, ""},
		{"constKey", true, ""},
		{"plainCmp", true, ""},
		// mutants: each is a fusion the code generator must not make
		{"iface", true, "uncomparable"},
		{"strct", true, "uncomparable"},
		{"arr", true, "uncomparable"},
		{"intDiv", true, "integer division"},
		{"signedShift", true, "signed count"},
		{"load", true, "a load"},
		{"call", true, "not a pure instruction"},
		{"otherKey", true, "another key"},
		{"otherMap", true, "another map"},
		{"commaOk", true, "not a plain map read"},
		{"otherBlock", true, "another block"},
		{"toString", true, "conversion"},
	} {
		p := fusePair(pkg.Func(c.fn))
		if p.Lookup == nil || p.Update == nil {
			t.Fatalf("%s: no lookup or no update", c.fn)
		}
		n, bad := MapFuses([]MapFuse{p}, c.two)
		if n != 1 {
			t.Errorf("%s: checked %d, want 1", c.fn, n)
		}
		switch {
		case c.want == "" && len(bad) > 0:
			t.Errorf("%s: rejected: %v", c.fn, bad)
		case c.want != "" && (len(bad) != 1 || !strings.Contains(bad[0], c.want)):
			t.Errorf("%s: got %v, want a reject with %q", c.fn, bad, c.want)
		}
	}
}
