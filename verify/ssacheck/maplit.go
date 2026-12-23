package ssacheck

// Folded map literals (internal/codegen maplit.go, MARMOT_LITCOPY and MARMOT_MAPLIT_ALL): the
// constant entries of a map literal go into two static arrays, keys and values, and one loop
// of map assignments runs at the place of the last folded update. A wrong fold gives a map
// that the program could not build: an entry with a value that is only known at run time
// becomes a zero value, a later update of the same key no longer wins, or a read sees entries
// before their place. This checker decides again, on its own rules, that every fold keeps the
// map that the updates build:
//
//	accept    a literal where every rule below holds
//	reject    anything else
//
// The rules, for a MakeMap m and its folded MapUpdates:
//
//	same      every folded update writes m and is in m's block
//	literal   the updates of the literal are the MapUpdates of m in m's block, in order, up
//	          to the first other instruction (DebugRefs aside) that uses m; every folded
//	          update is one of them, so no read or call sees m before the loop has run
//	order     either the folded updates are the first updates of the literal, in order (the
//	          loop runs them in the same order at the place of the last one), or every
//	          update of the literal has a Go constant key and no two keys are equal (no
//	          update overwrites another, so the order does not matter)
//	static    the key and the value of each folded update are static: a constant, a function
//	          without free variables, the address of a package variable, a conversion of one
//	          of those to a type with the same underlying type, a heap object or a local
//	          composite literal of the same function (whose image the static data holds), a
//	          slice of a whole local array, an interface made from a static value, or a load
//	          of a package variable that the static load checker accepts
//
// That the static bytes equal those values is the job of the static image code, which the
// conformance tests cover.

import (
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// MapLit is one folded map literal: its MakeMap and the updates that went into the static
// arrays, in order.
type MapLit struct {
	Map    *ssa.MakeMap
	Folded []*ssa.MapUpdate
}

// MapLits checks lits, the folded map literals of one function. staticLoad reports a load of
// a package variable that the compiler read as a static value (StaticLoads checks those).
// staticImage confirms that the allocation has an image and is not dynamic.
// MapLits returns the number of literals checked and the reasons for a reject.
func MapLits(lits []MapLit, staticLoad func(*ssa.UnOp) bool, staticImage func(*ssa.Alloc) bool) (int, []string) {
	var bad []string
	for _, l := range lits {
		if why := mapLit(l, staticLoad, staticImage); why != "" {
			bad = append(bad, fmt.Sprintf("a folded map literal %s, but %s", describe(l.Map), why))
		}
	}
	return len(lits), bad
}

func mapLit(l MapLit, staticLoad func(*ssa.UnOp) bool, staticImage func(*ssa.Alloc) bool) string {
	m := l.Map
	if len(l.Folded) == 0 {
		return "it folds no update"
	}
	b := m.Block()
	for _, u := range l.Folded {
		if u.Map != ssa.Value(m) || u.Block() != b {
			return fmt.Sprintf("%s does not write the map in its block", describe(u))
		}
	}
	// The updates of the literal.
	var lit []*ssa.MapUpdate
	pos := map[*ssa.MapUpdate]int{}
	var ops []*ssa.Value
	for _, in := range b.Instrs {
		if u, ok := in.(*ssa.MapUpdate); ok && u.Map == ssa.Value(m) {
			pos[u] = len(lit)
			lit = append(lit, u)
			continue
		}
		if _, dbg := in.(*ssa.DebugRef); dbg {
			continue
		}
		used := false
		for _, op := range in.Operands(ops[:0]) {
			if op != nil && *op == ssa.Value(m) {
				used = true
			}
		}
		if used {
			break
		}
	}
	for i, u := range l.Folded {
		p, ok := pos[u]
		if !ok {
			return fmt.Sprintf("%s comes after a use of the map", describe(u))
		}
		if i > 0 && p <= pos[l.Folded[i-1]] {
			return fmt.Sprintf("%s is out of order", describe(u))
		}
	}
	prefix := true
	for i, u := range l.Folded {
		if pos[u] != i {
			prefix = false
		}
	}
	if !prefix {
		seen := map[string]bool{}
		for _, u := range lit {
			c, ok := u.Key.(*ssa.Const)
			if !ok || c.Value == nil {
				return fmt.Sprintf("the folded updates are not the first ones, and %s has no constant key", describe(u))
			}
			k := c.Value.ExactString()
			if seen[k] {
				return fmt.Sprintf("the folded updates are not the first ones, and %s repeats a key", describe(u))
			}
			seen[k] = true
		}
	}
	fn := m.Parent()
	for _, u := range l.Folded {
		if !isStatic(u.Key, fn, staticLoad, staticImage, 0) {
			return fmt.Sprintf("the key of %s is not static", describe(u))
		}
		if !isStatic(u.Value, fn, staticLoad, staticImage, 0) {
			return fmt.Sprintf("the value of %s is not static", describe(u))
		}
	}
	return ""
}

// isStatic reports whether v is known at compile time, by the static rule of the package
// comment.
func isStatic(v ssa.Value, fn *ssa.Function, staticLoad func(*ssa.UnOp) bool, staticImage func(*ssa.Alloc) bool, depth int) bool {
	if depth > 8 {
		return false
	}
	switch x := v.(type) {
	case *ssa.Const:
		return true
	case *ssa.Function:
		return len(x.FreeVars) == 0
	case *ssa.Global:
		return true
	case *ssa.ChangeType:
		switch x.X.(type) {
		case *ssa.Function, *ssa.Global, *ssa.Const:
			return isStatic(x.X, fn, staticLoad, staticImage, depth+1)
		}
		return false
	case *ssa.Alloc:
		return x.Heap && x.Parent() == fn && staticImage != nil && staticImage(x)
	case *ssa.UnOp:
		if x.Op != token.MUL {
			return false
		}
		switch y := x.X.(type) {
		case *ssa.Global:
			return staticLoad != nil && staticLoad(x)
		case *ssa.Alloc:
			return !y.Heap && y.Parent() == fn && staticImage != nil && staticImage(y)
		}
		return false
	case *ssa.Slice:
		a, ok := x.X.(*ssa.Alloc)
		if !ok || a.Parent() != fn || x.Low != nil || x.High != nil || x.Max != nil {
			return false
		}
		_, arr := a.Type().(*types.Pointer).Elem().Underlying().(*types.Array)
		return arr && staticImage != nil && staticImage(a)
	case *ssa.MakeInterface:
		return isStatic(x.X, fn, staticLoad, staticImage, depth+1)
	}
	return false
}
