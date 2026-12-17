package ssacheck

// Pointer-free sections (internal/codegen/noptr.go): the collector does not scan them, so a
// variable there must hold no pointer. The check computes the variable's pointer words from
// its type with its own layout walk: a word holds a pointer when the type puts a pointer,
// unsafe.Pointer, string, slice, map, channel, func or interface there.

import (
	"fmt"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// Noptr returns "" when a variable of type t holds no pointer word, else why not.
func Noptr(t types.Type) string {
	if p := firstPtr(t, map[types.Type]bool{}); p != "" {
		return fmt.Sprintf("type %s holds a pointer (%s) but is in a pointer-free section", t, p)
	}
	return ""
}

// firstPtr names the first pointer-holding component of t, or "".
func firstPtr(t types.Type, seen map[types.Type]bool) string {
	if seen[t] {
		return ""
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch u.Kind() {
		case types.String, types.UnsafePointer, types.UntypedString, types.UntypedNil:
			return u.String()
		}
		return ""
	case *types.Array:
		if u.Len() == 0 {
			return ""
		}
		if p := firstPtr(u.Elem(), seen); p != "" {
			return "element " + p
		}
		return ""
	case *types.Struct:
		for f := range u.Fields() {
			if p := firstPtr(f.Type(), seen); p != "" {
				return "field " + f.Name() + ": " + p
			}
		}
		return ""
	case *types.Pointer, *types.Slice, *types.Map, *types.Chan, *types.Signature, *types.Interface:
		return t.String()
	case *types.Tuple: // a call's results; empty for a call with none
		for v := range u.Variables() {
			if p := firstPtr(v.Type(), seen); p != "" {
				return "result " + p
			}
		}
		return ""
	}
	// Type parameters and anything unknown: may hold pointers.
	return "unknown type " + t.String()
}

// AddrInts checks a function of the runtime packages, whose variables without a uintptr are
// in pointer-free sections: no address may reach another integer type there. It returns the
// conversions it checked (of a value to a non-uintptr integer type) and those whose operand
// derives from a pointer: a uintptr made from an unsafe.Pointer, through arithmetic, phis and
// other conversions. An address that reaches fn as a uintptr parameter or through memory is
// out of its sight. AddrIntsAllow lists the functions whose conversions are audited.
func AddrInts(fn *ssa.Function) (int, []string) {
	n := 0
	var bad []string
	memo := map[ssa.Value]bool{}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			c, ok := in.(*ssa.Convert)
			if !ok || !nonUintptrInt(c.Type()) {
				continue
			}
			n++
			if !fromPointer(c.X, memo) {
				continue
			}
			p := fn.Prog.Fset.Position(c.Pos())
			at := fmt.Sprintf("%s:%d", shortFile(p.Filename), p.Line)
			if !AddrIntsAllow[fn.String()] {
				bad = append(bad, fmt.Sprintf("%s: an address converted to %s at %s", fn, c.Type(), at))
			}
		}
	}
	return n, bad
}

// AddrIntsAllow are the runtime functions that turn an address into another integer type
// for a value that no variable keeps: a hash seed, a printed address, a map key of the
// fast32ptr and fast64ptr paths (a map typed with pointer keys scans its buckets as such),
// and the weak pointer table, which hides its address on purpose.
var AddrIntsAllow = map[string]bool{
	"runtime.initg":                            true,
	"runtime.printpointer":                     true,
	"runtime.gccompat_mapassign_fast32ptr":     true,
	"runtime.gccompat_mapassign_fast64ptr":     true,
	"runtime.weak_runtime_registerWeakPointer": true,
}

func nonUintptrInt(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsInteger != 0 && b.Kind() != types.Uintptr
}

// fromPointer reports whether integer value v may hold an address made in this function.
func fromPointer(v ssa.Value, memo map[ssa.Value]bool) bool {
	if r, ok := memo[v]; ok {
		return r
	}
	memo[v] = false // a cycle through phis adds nothing
	r := false
	switch x := v.(type) {
	case *ssa.Convert:
		if b, ok := x.X.Type().Underlying().(*types.Basic); ok && b.Kind() == types.UnsafePointer {
			r = true
		} else {
			r = fromPointer(x.X, memo)
		}
	case *ssa.BinOp:
		px, py := fromPointer(x.X, memo), fromPointer(x.Y, memo)
		// The difference of two addresses is an offset, not an address.
		r = (px || py) && !(x.Op == token.SUB && px && py)
	case *ssa.UnOp:
		if x.Op != token.MUL { // a load reads memory: out of sight, like a parameter
			r = fromPointer(x.X, memo)
		}
	case *ssa.Phi:
		for _, e := range x.Edges {
			if fromPointer(e, memo) {
				r = true
				break
			}
		}
	case *ssa.ChangeType:
		r = fromPointer(x.X, memo)
	}
	memo[v] = r
	return r
}

func shortFile(f string) string {
	if i := strings.LastIndexByte(f, '/'); i >= 0 {
		return f[i+1:]
	}
	return f
}
