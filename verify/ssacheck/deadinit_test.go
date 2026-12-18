package ssacheck

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

const deadInitSrc = `package p

var d = 3

func newInt() *int { return new(int) }

var tab = map[string]int{"a": 1, "b": 2}

var rec = struct {
	a, b int
	m    map[string]int
}{1, 2, map[string]int{"c": 3}}

var readTab = map[string]int{"a": 1}

func get() int { return readTab["a"] }

var addrTab = map[string]int{"a": 1}

var ptr = &addrTab

var held = map[string]*int{"a": newInt()}

var ifaceKey = map[any]int{1: 1}

var quo = 10 / d
`

// dropInit returns the instructions of init that feed the stores to the named variables, as
// dead initializer removal would drop them. Calls stay unless withCalls is set.
func dropInit(init *ssa.Function, withCalls bool, names ...string) map[ssa.Instruction]bool {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	drop := map[ssa.Instruction]bool{}
	var work []ssa.Instruction
	for _, b := range init.Blocks {
		for _, in := range b.Instrs {
			st, ok := in.(*ssa.Store)
			if !ok {
				continue
			}
			v := st.Addr
			for {
				if fa, ok := v.(*ssa.FieldAddr); ok {
					v = fa.X
					continue
				}
				if ia, ok := v.(*ssa.IndexAddr); ok {
					v = ia.X
					continue
				}
				break
			}
			if g, ok := v.(*ssa.Global); ok && want[g.Name()] {
				work = append(work, st)
			}
		}
	}
	for len(work) > 0 {
		in := work[len(work)-1]
		work = work[:len(work)-1]
		if drop[in] {
			continue
		}
		if _, isCall := in.(*ssa.Call); isCall && !withCalls {
			continue
		}
		drop[in] = true
		if v, ok := in.(ssa.Value); ok {
			_, addr := in.(*ssa.Alloc)
			switch in.(type) {
			case *ssa.FieldAddr, *ssa.IndexAddr:
				addr = true
			}
			for _, r := range *v.Referrers() {
				switch x := r.(type) {
				case *ssa.MapUpdate:
					work = append(work, r)
				case *ssa.FieldAddr, *ssa.IndexAddr:
					if addr {
						work = append(work, r)
					}
				case *ssa.Store:
					if addr && x.Addr == v {
						work = append(work, r)
					}
				}
			}
		}
		for _, o := range in.Operands(nil) {
			if oi, ok := (*o).(ssa.Instruction); ok && oi.Parent() == init {
				work = append(work, oi)
			}
		}
	}
	return drop
}

func TestDeadInit(t *testing.T) {
	pkg := buildSSA(t, deadInitSrc)
	init := pkg.Func("init")
	var fns []*ssa.Function
	for _, m := range pkg.Members {
		if fn, ok := m.(*ssa.Function); ok {
			fns = append(fns, fn)
		}
	}
	uses := IndexGlobalUses(fns)
	for _, c := range []struct {
		name      string
		vars      []string
		withCalls bool
		linked    bool
		keep      func(ssa.Instruction) bool // an instruction that stays although dropInit drops it
		why       string                     // a word of the reason; "" accepts
	}{
		{name: "unread map", vars: []string{"tab"}},
		{name: "unread struct", vars: []string{"rec"}},
		{name: "read elsewhere", vars: []string{"readTab"}, why: "is read"},
		{name: "address stored", vars: []string{"addrTab"}, why: "is read"},
		{name: "call result", vars: []string{"held"}, why: "holds a reference"},
		{name: "call dropped", vars: []string{"held"}, withCalls: true, why: "call"},
		{name: "interface key", vars: []string{"ifaceKey"}, why: "interface"},
		{name: "linkname", vars: []string{"tab"}, linked: true, why: "linkname"},
		{name: "division", vars: []string{"quo"}, why: "division"},
		{name: "update stays", vars: []string{"tab"}, why: "uses its value",
			keep: func(in ssa.Instruction) bool { _, ok := in.(*ssa.MapUpdate); return ok }},
	} {
		drop := dropInit(init, c.withCalls, c.vars...)
		if len(drop) == 0 {
			t.Fatalf("%s: nothing to drop", c.name)
		}
		if c.keep != nil {
			for in := range drop {
				if c.keep(in) {
					delete(drop, in)
					break
				}
			}
		}
		gone := func(in ssa.Instruction) bool { return drop[in] }
		n, bad := DeadInit(init, drop, gone, uses, func(*ssa.Global) bool { return c.linked })
		if n == 0 {
			t.Fatalf("%s: nothing checked", c.name)
		}
		got := strings.Join(bad, "; ")
		switch {
		case c.why == "" && got != "":
			t.Errorf("%s: rejected: %s", c.name, got)
		case c.why != "" && !strings.Contains(got, c.why):
			t.Errorf("%s: want a reject naming %q, got %q", c.name, c.why, got)
		}
	}
}
