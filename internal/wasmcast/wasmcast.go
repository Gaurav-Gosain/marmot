// Package wasmcast finds conversions between pointer types that agree in
// size on gc's 64-bit layout and do not on marmot's wasm layout.
//
// gc lays out wasm as a 64-bit target: pointers, int and uintptr are 8
// bytes. marmot's wasm target has 32-bit memory and 4-byte pointers
// (internal/target/sizes.go). Code that reads or writes one through the
// other, as in atomic.StoreUintptr((*uintptr)(unsafe.Pointer(&slots[i])), v)
// with slots a []unsafe.Pointer, works with gc and writes past the slot
// with marmot.
//
// The check follows each unsafe.Pointer that is converted to a pointer *T
// back, through conversions, changes of type and phis, to the pointers *U
// it was made from. It reports the conversion when some part of T and some
// part of U at offset 0 (the type itself, a first field, an array element)
// have the same size with gc and no such pair has the same size on wasm.
// Pointers made from integers (uintptr arithmetic) and from unsafe.Add are
// not followed: their origin is not a typed pointer.
package wasmcast

import (
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// A Finding is one conversion that the layouts disagree on.
type Finding struct {
	Pos      token.Pos
	From, To types.Type // the pointee types *From and *To
	GC       int64      // the size both parts have with gc
	Wasm     [2]int64   // the sizes of those parts on wasm (From's, To's)
}

func (f Finding) String() string {
	return fmt.Sprintf("conversion from *%s to *%s: %d bytes each with gc, %d and %d bytes on wasm",
		f.From, f.To, f.GC, f.Wasm[0], f.Wasm[1])
}

// Check returns the findings in fn, with wasm and gc the two layouts.
func Check(fn *ssa.Function, wasm, gc types.Sizes) []Finding {
	if fn.TypeParams().Len() > 0 && len(fn.TypeArgs()) == 0 {
		return nil // a generic body: its instances are checked
	}
	var out []Finding
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			c, ok := in.(*ssa.Convert)
			if !ok || !isUnsafePointer(c.X.Type()) {
				continue
			}
			to, ok := c.Type().Underlying().(*types.Pointer)
			if !ok {
				continue
			}
			for _, from := range origins(c.X, map[ssa.Value]bool{}) {
				if f, bad := compare(from, to.Elem(), wasm, gc); bad {
					f.Pos = c.Pos()
					out = append(out, f)
				}
			}
		}
	}
	return out
}

func isUnsafePointer(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() == types.UnsafePointer
}

// origins returns the pointee types of the typed pointers that v, an
// unsafe.Pointer, was converted from.
func origins(v ssa.Value, seen map[ssa.Value]bool) []types.Type {
	if seen[v] {
		return nil
	}
	seen[v] = true
	switch v := v.(type) {
	case *ssa.Convert:
		if p, ok := v.X.Type().Underlying().(*types.Pointer); ok {
			return []types.Type{p.Elem()}
		}
		if isUnsafePointer(v.X.Type()) {
			return origins(v.X, seen)
		}
	case *ssa.ChangeType:
		return origins(v.X, seen)
	case *ssa.Phi:
		var out []types.Type
		for _, e := range v.Edges {
			out = append(out, origins(e, seen)...)
		}
		return out
	}
	return nil
}

// parts returns t and the types at offset 0 inside it: a struct's first
// field and an array's element, recursively.
func parts(t types.Type) []types.Type {
	out := []types.Type{t}
	for {
		switch u := t.Underlying().(type) {
		case *types.Struct:
			if u.NumFields() == 0 {
				return out
			}
			t = u.Field(0).Type()
		case *types.Array:
			if u.Len() == 0 {
				return out
			}
			t = u.Elem()
		default:
			return out
		}
		out = append(out, t)
	}
}

// sizeof is s.Sizeof(t), and false for a type that has no size: one that
// involves a type parameter (the body of a generic function, which the
// SSA program also holds uninstantiated), on which go/types asserts.
func sizeof(s types.Sizes, t types.Type) (n int64, ok bool) {
	defer func() {
		if recover() != nil {
			n, ok = 0, false
		}
	}()
	return s.Sizeof(t), true
}

// compare reports whether a conversion from *from to *to agrees in size
// with gc and not on wasm.
func compare(from, to types.Type, wasm, gc types.Sizes) (Finding, bool) {
	if types.Identical(from, to) {
		return Finding{}, false
	}
	var f Finding
	found := false
	for _, a := range parts(from) {
		for _, b := range parts(to) {
			ga, ok1 := sizeof(gc, a)
			gb, ok2 := sizeof(gc, b)
			if !ok1 || !ok2 || ga == 0 || ga != gb {
				continue
			}
			wa, _ := sizeof(wasm, a)
			wb, _ := sizeof(wasm, b)
			if wa == wb {
				return Finding{}, false // a part that agrees on both layouts
			}
			if !found {
				f, found = Finding{From: from, To: to, GC: ga, Wasm: [2]int64{wa, wb}}, true
			}
		}
	}
	return f, found
}
