package ssacheck

// Read-only byte conversions (internal/codegen ops.go readOnlyBytes and roconv.go): a
// []byte(s) conversion whose result the compiler makes alias the string's bytes instead of
// copying them. String data is shared and may be in read-only memory, so nothing may write
// through the result, then or later. The root is the Convert. Its uses may be len and cap,
// loads of its elements, and, under Env.ROConv (MARMOT_ROCONV), arguments of calls whose
// callee never writes through that parameter and does not keep it. This file shares no
// code with roconv.go; it computes its own summaries of written parameters.

import (
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// ReadOnlyBytes checks the conversions of fn whose result aliases the string. It returns
// the number checked and a reason for each rejected one.
func ReadOnlyBytes(fn *ssa.Function, convs []*ssa.Convert, env *Env) (int, []string) {
	c := &esc{env: env, running: map[sumKey]bool{}}
	w := &written{c: c, running: map[wrKey]bool{}}
	var bad []string
	for _, v := range convs {
		if v.Parent() != fn || !bytesConv(v) || !isString(v.X.Type()) {
			bad = append(bad, fmt.Sprintf("%s: %s (%s) aliases a string, but it is not a []byte(s) conversion of the function", fn, v.Name(), v))
			continue
		}
		if why := w.rootUses(v); why != "" {
			bad = append(bad, fmt.Sprintf("%s: %s (%s) aliases the string's bytes, but %s", fn, v.Name(), v, why))
		}
	}
	return len(convs), bad
}

// wrKey is slice parameter i of fn.
type wrKey struct {
	fn *ssa.Function
	i  int
}

type written struct {
	c       *esc
	running map[wrKey]bool
	cycle   bool // the current summary assumed a recursive one
}

// rootUses: "" when every use of conversion v only reads it and keeps nothing.
func (w *written) rootUses(v *ssa.Convert) string {
	for _, r := range *v.Referrers() {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.IndexAddr:
			if !loadsOnly(x) {
				return "an element address is used other than by loads"
			}
		case *ssa.Call:
			if bi, ok := x.Call.Value.(*ssa.Builtin); ok && (bi.Name() == "len" || bi.Name() == "cap") {
				continue
			}
			if !w.c.env.ROConv {
				return "it is a call argument (MARMOT_ROCONV is off)"
			}
			if why := w.callWrites(&x.Call, v); why != "" {
				return why
			}
			if why := w.c.call(&x.Call, v, nil, map[ssa.Value]bool{}, false, noResult); why != "" {
				return "the callee may keep it: " + why
			}
		default:
			return fmt.Sprintf("it is used by %T", r)
		}
	}
	return ""
}

// loadsOnly: pointer x is only loaded through, directly or through element addresses of
// an array it points to.
func loadsOnly(x ssa.Value) bool {
	for _, r := range *x.Referrers() {
		switch u := r.(type) {
		case *ssa.DebugRef:
		case *ssa.UnOp:
			if u.Op != token.MUL {
				return false
			}
		case *ssa.IndexAddr:
			if u.X != x || !loadsOnly(u) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// callWrites: "" when call cc never writes the elements of slice t, which it gets as an
// argument.
func (w *written) callWrites(cc *ssa.CallCommon, t ssa.Value) string {
	if cc.Value == t {
		return "it is called"
	}
	if bi, ok := cc.Value.(*ssa.Builtin); ok {
		switch bi.Name() {
		case "len", "cap", "print", "println":
			return ""
		case "copy", "append":
			if len(cc.Args) > 0 && cc.Args[0] != t {
				return "" // only the source
			}
			return "it is the destination of " + bi.Name()
		}
		return "it is an argument of builtin " + bi.Name()
	}
	var callee *ssa.Function
	first := 0
	if cc.IsInvoke() {
		var from *ssa.Function
		for _, a := range cc.Args {
			if a == t {
				from = t.Parent()
			}
		}
		callee = w.c.invokeCallee(from, cc)
		first = 1
		if callee == nil {
			return "it is an argument of an interface call of unknown code"
		}
	} else if fn, ok := cc.Value.(*ssa.Function); ok {
		callee = fn
	} else {
		return "it is an argument of a call of unknown code"
	}
	for i, a := range cc.Args {
		if a != t {
			continue
		}
		if !w.c.sameUnit(t.Parent(), callee) {
			if w.c.env.ImportWritten == nil {
				return fmt.Sprintf("argument %d of %s, compiled elsewhere", first+i, callee)
			}
			bits, ok := w.c.env.ImportWritten(callee)
			if !ok || first+i >= 64 || bits&(1<<(first+i)) != 0 {
				return fmt.Sprintf("argument %d of %s, compiled elsewhere, may be written", first+i, callee)
			}
			continue
		}
		if w.paramWritten(callee, first+i) {
			return fmt.Sprintf("argument %d of %s may be written", first+i, callee)
		}
	}
	return ""
}

// paramWritten: fn may write the elements of slice parameter i (receiver first), or keep
// the slice where code could. Unknown code counts as writing, and so does recursion.
func (w *written) paramWritten(fn *ssa.Function, i int) bool {
	generic := fn.TypeParams().Len() > 0 && len(fn.TypeArgs()) == 0
	if len(fn.Blocks) == 0 || i >= len(fn.Params) || generic || !w.c.bodyLinks(fn) {
		return true
	}
	if _, ok := fn.Params[i].Type().Underlying().(*types.Slice); !ok {
		return true
	}
	k := wrKey{fn, i}
	if r, ok := w.c.env.lookupWritten(k); ok {
		return r
	}
	if w.running[k] {
		w.cycle = true
		return true
	}
	w.running[k] = true
	outer := w.cycle
	w.cycle = false
	r := w.sliceWrites(fn.Params[i], map[ssa.Value]bool{}) != ""
	delete(w.running, k)
	if !w.cycle {
		w.c.env.storeWritten(k, r)
	}
	w.cycle = w.cycle || outer
	return r
}

// sliceWrites: "" when nothing writes the elements of slice v or keeps it.
func (w *written) sliceWrites(v ssa.Value, seen map[ssa.Value]bool) string {
	if seen[v] {
		return ""
	}
	seen[v] = true
	refs := v.Referrers()
	if refs == nil {
		return ""
	}
	for _, r := range *refs {
		switch x := r.(type) {
		case *ssa.DebugRef, *ssa.BinOp:
		case *ssa.Slice, *ssa.Phi, *ssa.ChangeType:
			if why := w.sliceWrites(x.(ssa.Value), seen); why != "" {
				return why
			}
		case *ssa.IndexAddr:
			if !loadsOnly(x) {
				return "an element address is used other than by loads"
			}
		case *ssa.SliceToArrayPointer:
			if !loadsOnly(x) {
				return "an array pointer is used other than by loads"
			}
		case *ssa.Convert:
			if !isString(x.Type()) {
				return "it is converted to " + x.Type().String()
			}
		case *ssa.Call:
			if why := w.callWrites(&x.Call, v); why != "" {
				return why
			}
		default:
			return fmt.Sprintf("it is used by %T", r)
		}
	}
	return ""
}
