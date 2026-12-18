package ssacheck

// Dead initializer removal (internal/codegen staticinit.go removeDeadInit, MARMOT_DEADINIT):
// the package initializer skips the stores to a package variable that the program never
// reads, together with the computations that only feed them. A wrong drop shows up as a
// variable that holds its zero value where the program reads it, a panic that does not
// happen, or an object that becomes unreachable too early (its finalizer runs). This checker
// decides again, on its own rules, that every dropped instruction can go:
//
//	accept    a drop where every instruction passes the rules below
//	reject    anything else
//
// The rules, for each dropped instruction other than a DebugRef:
//
//	kind      Store, MapUpdate, MakeMap, or an instruction on the DeferElide allowlist that
//	          is not a call or a receive. Index of an array value with a constant index in
//	          range also passes. A call, a Slice or a channel operation never passes.
//	panics    the instruction cannot panic: the DeferElide rule for its kind. A Store goes
//	          through a pointer that cannot be nil. A MapUpdate writes to a map made by a
//	          dropped MakeMap (not nil), with a key type that cannot hold an interface value
//	          (an uncomparable dynamic key panics).
//	uses      every instruction that uses its value is gone too (dropped, or replaced by
//	          static data).
//	operands  every operand that holds pointers and comes from an instruction that stays is
//	          gone too. Else the dropped instruction held the last reference to a value
//	          that stays (os.Stdout = NewFile(...)), and the collector can free it.
//	root      a Store or a MapUpdate writes into memory that only the dropped code reaches:
//	          a package variable that nothing reads (below), an Alloc or a MakeMap that is
//	          dropped too, through FieldAddr and IndexAddr steps that are gone too.
//
// A package variable is unread when it belongs to the initializer's package, nothing names
// it by symbol (linked), and every use of it in a reachable function is in the package
// initializer and writes it: a Store into its address, or a FieldAddr or IndexAddr of it
// whose every use is again such a write. Any other use reads it: a load, a call argument,
// a Store of its address into other memory (var p = &g). A DebugRef is neither a read nor
// a write: the rule must hold without one.

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"sync"

	"golang.org/x/tools/go/ssa"
)

// GlobalUses lists, for each package variable, the instructions of reachable functions that
// use it as an operand.
type GlobalUses struct {
	uses map[*ssa.Global][]globalUse
}

type globalUse struct {
	fn *ssa.Function
	in ssa.Instruction
}

// IndexGlobalUses builds the uses of package variables in fns, the reachable functions.
func IndexGlobalUses(fns []*ssa.Function) *GlobalUses {
	u := &GlobalUses{uses: map[*ssa.Global][]globalUse{}}
	var ops []*ssa.Value
	for _, fn := range fns {
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				ops = in.Operands(ops[:0])
				for _, o := range ops {
					if o == nil {
						continue
					}
					if g, ok := (*o).(*ssa.Global); ok {
						u.uses[g] = append(u.uses[g], globalUse{fn, in})
					}
				}
			}
		}
	}
	return u
}

// LazyGlobalUses builds a GlobalUses once, on first use, from the functions fns returns.
type LazyGlobalUses struct {
	once sync.Once
	u    *GlobalUses
}

// Get returns the index, built from fns on the first call.
func (l *LazyGlobalUses) Get(fns func() []*ssa.Function) *GlobalUses {
	l.once.Do(func() { l.u = IndexGlobalUses(fns()) })
	return l.u
}

// DeadInit checks the instructions that dead initializer removal dropped from init, the
// package initializer. gone reports an instruction that does not run (dropped, or replaced
// by static data); linked reports a package variable that something names by symbol. It
// returns the number of dropped instructions checked and the reasons for a reject.
func DeadInit(init *ssa.Function, dropped map[ssa.Instruction]bool, gone func(ssa.Instruction) bool,
	uses *GlobalUses, linked func(*ssa.Global) bool) (int, []string) {
	c := &deadInitCheck{init: init, dropped: dropped, gone: gone, uses: uses, linked: linked,
		elide: &elideCheck{memo: map[elideKey]string{}}, unread: map[*ssa.Global]string{}}
	n := 0
	var bad []string
	for _, b := range init.Blocks {
		for _, in := range b.Instrs {
			if !dropped[in] {
				continue
			}
			if _, ok := in.(*ssa.DebugRef); ok {
				continue
			}
			n++
			if why := c.check(in); why != "" {
				bad = append(bad, fmt.Sprintf("%s: the initializer drops %s, but %s", init, describe(in), why))
			}
		}
	}
	return n, bad
}

type deadInitCheck struct {
	init    *ssa.Function
	dropped map[ssa.Instruction]bool
	gone    func(ssa.Instruction) bool
	uses    *GlobalUses
	linked  func(*ssa.Global) bool
	elide   *elideCheck
	unread  map[*ssa.Global]string // memo of globalUnread
}

func (c *deadInitCheck) check(in ssa.Instruction) string {
	if why := c.kind(in); why != "" {
		return why
	}
	if v, ok := in.(ssa.Value); ok {
		if refs := v.Referrers(); refs != nil {
			for _, r := range *refs {
				if _, ok := r.(*ssa.DebugRef); ok {
					continue
				}
				if !c.gone(r) {
					return fmt.Sprintf("%s uses its value and stays", describe(r))
				}
			}
		}
	}
	for _, o := range in.Operands(nil) {
		if o == nil || *o == nil {
			continue
		}
		if oi, ok := (*o).(ssa.Instruction); ok && !c.gone(oi) && firstPtr((*o).Type(), map[types.Type]bool{}) != "" {
			return fmt.Sprintf("it holds a reference to %s, which stays", describe(oi))
		}
	}
	switch x := in.(type) {
	case *ssa.Store:
		return c.root(x.Addr)
	case *ssa.MapUpdate:
		return c.root(x.Map)
	}
	return ""
}

// kind applies the kind and panic rules.
func (c *deadInitCheck) kind(in ssa.Instruction) string {
	switch x := in.(type) {
	case *ssa.Store:
		if !nonNilPtr(x.Addr, nil) {
			return "the store goes through a pointer that can be nil"
		}
		return ""
	case *ssa.MapUpdate:
		mm, ok := x.Map.(*ssa.MakeMap)
		if !ok || !c.dropped[mm] {
			return "the map update writes to a map that is not a dropped make"
		}
		if mayHoldInterface(x.Key.Type(), 0) {
			return "the map key type can hold an interface value (an uncomparable key panics)"
		}
		return ""
	case *ssa.MakeMap:
		return ""
	case *ssa.Index:
		at, ok := x.X.Type().Underlying().(*types.Array)
		k, isConst := x.Index.(*ssa.Const)
		if !ok || !isConst || k.Value == nil {
			return "an index that is not a constant into an array value"
		}
		i, exact := constant.Int64Val(constant.ToInt(k.Value))
		if !exact || i < 0 || i >= at.Len() {
			return "a constant index out of range"
		}
		return ""
	case *ssa.Call, *ssa.Go, *ssa.Defer:
		return "a call is not on the list"
	case *ssa.UnOp:
		if x.Op == token.ARROW {
			return "a channel receive is not on the list"
		}
	}
	return c.elide.instr(in, nil)
}

// root applies the root rule to the address or map v that a dropped write goes to.
func (c *deadInitCheck) root(v ssa.Value) string {
	for range 64 {
		switch x := v.(type) {
		case *ssa.Global:
			return c.globalUnread(x)
		case *ssa.Alloc, *ssa.MakeMap:
			if !c.dropped[x.(ssa.Instruction)] {
				return fmt.Sprintf("it writes into %s, which stays", describe(x.(ssa.Instruction)))
			}
			return ""
		case *ssa.FieldAddr:
			if !c.gone(x) {
				return fmt.Sprintf("it writes through %s, which stays", describe(x))
			}
			v = x.X
		case *ssa.IndexAddr:
			if !c.gone(x) {
				return fmt.Sprintf("it writes through %s, which stays", describe(x))
			}
			v = x.X
		default:
			return fmt.Sprintf("it writes into memory that %s reaches (not a dropped object or an unread variable)", v.Name())
		}
	}
	return "the address is too deep"
}

// globalUnread returns "" when g is an unread package variable, else why not.
func (c *deadInitCheck) globalUnread(g *ssa.Global) string {
	if why, ok := c.unread[g]; ok {
		return why
	}
	why := c.globalUnread1(g)
	c.unread[g] = why
	return why
}

func (c *deadInitCheck) globalUnread1(g *ssa.Global) string {
	if g.Pkg != c.init.Pkg {
		return fmt.Sprintf("the variable %s belongs to another package", g)
	}
	if c.linked(g) {
		return fmt.Sprintf("the variable %s is named by symbol (//go:linkname)", g)
	}
	for _, u := range c.uses.uses[g] {
		if _, ok := u.in.(*ssa.DebugRef); ok {
			continue
		}
		if u.fn != c.init || !onlyWrites(u.in, g) {
			return fmt.Sprintf("the variable %s is read: %s in %s", g, describe(u.in), u.fn)
		}
	}
	return ""
}

// onlyWrites reports whether in, a use of g, only writes into g's memory.
func onlyWrites(in ssa.Instruction, g ssa.Value) bool {
	switch x := in.(type) {
	case *ssa.Store:
		return x.Addr == g && x.Val != g
	case *ssa.FieldAddr:
		return addrOnlyWritten(x, 0)
	case *ssa.IndexAddr:
		return x.Index != g && addrOnlyWritten(x, 0)
	}
	return false
}

// addrOnlyWritten reports whether every use of the address v writes into it.
func addrOnlyWritten(v ssa.Value, depth int) bool {
	if depth > 32 {
		return false
	}
	for _, r := range *v.Referrers() {
		switch x := r.(type) {
		case *ssa.Store:
			if x.Addr != v || x.Val == v {
				return false
			}
		case *ssa.FieldAddr:
			if !addrOnlyWritten(x, depth+1) {
				return false
			}
		case *ssa.IndexAddr:
			if x.Index == v || !addrOnlyWritten(x, depth+1) {
				return false
			}
		case *ssa.DebugRef:
		default:
			return false
		}
	}
	return true
}
