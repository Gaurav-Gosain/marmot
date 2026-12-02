package ssacheck

// Pointer-free sections (internal/codegen/noptr.go): the collector does not scan them, so a
// variable there must hold no pointer. The check computes the variable's pointer words from
// its type with its own layout walk: a word holds a pointer when the type puts a pointer,
// unsafe.Pointer, string, slice, map, channel, func or interface there.

import (
	"fmt"
	"go/types"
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
