package codegen

import (
	"go/token"
	"go/types"
	"os"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
	"golang.org/x/tools/go/ssa"
)

// Map read-modify-write fusion. For
//
//	m[k] op= x, m[k]++              (always: gc's order)
//	v := m[k]; ...; m[k] = w        (MARMOT_MAPFUSE)
//
// in one block, where everything between the lookup and the update is
// arithmetic that cannot panic (no calls, loads, stores, divisions or
// conversions that can fail), the lookup becomes one mapassign that
// returns the slot (inserting the zero value when k is missing, which is
// what the lookup would have read), and the update stores to that slot.
//
// gc compiles m[k] op= x as one mapassign when op cannot panic (for / and %
// it reads, divides, then assigns; a shift by a negative count panics after
// the assignment), so the nil map check and the key's hash
// come in the assignment's order: a nil map panics with the assignment's
// message, also for a key of an unhashable dynamic type. go/ssa gives the
// read and the write of one op= the same position (the '['); x is evaluated
// before the read. In the two-statement form the lookup hashes the key
// first, so it is fused only with a key type that holds no interface;
// otherwise the only difference is a nil map, which panics at the lookup
// instead of at the update, with nothing observable in between.
// verify/ssacheck mapfuse.go checks each fusion.

// opAssign reports whether l and u are the read and the write of one
// m[k] op= x or m[k]++.
func opAssign(l *ssa.Lookup, u *ssa.MapUpdate) bool {
	return l.Pos().IsValid() && l.Pos() == u.Pos()
}

func (f *funcGen) findMapFusions() {
	if os.Getenv("MARMOT_NO_MAPFUSE") != "" || f.safe(famMapFuse) {
		return
	}
	for _, b := range f.fn.Blocks {
		for i, instr := range b.Instrs {
			l, ok := instr.(*ssa.Lookup)
			if !ok || l.CommaOk {
				continue
			}
			if _, isMap := l.X.Type().Underlying().(*types.Map); !isMap || f.sunk[l] {
				continue
			}
			signedShift := false // a shift by a signed count runs between: only m[k] op= x
			for k := i + 1; k < len(b.Instrs); k++ {
				x := b.Instrs[k]
				if len(f.sinkBefore[x]) > 0 || f.sunk[x] || f.skipInstr[x] {
					break
				}
				if u, ok := x.(*ssa.MapUpdate); ok {
					if u.Map == l.X && sameKey(u.Key, l.Index) &&
						(opAssign(l, u) || optMapFuse && !signedShift && !containsInterface(mapTypeOf(l.X.Type()).Key(), 0)) {
						if f.fuseLookup == nil {
							f.fuseLookup = map[*ssa.Lookup]*ssa.MapUpdate{}
							f.fuseSlot = map[*ssa.MapUpdate]string{}
						}
						f.fuseLookup[l] = u
						f.mapFuseChecks = append(f.mapFuseChecks, ssacheck.MapFuse{Lookup: l, Update: u})
					}
					break
				}
				if !cannotPanic(x) {
					if isSignedShift(x) {
						// gc's m[k] <<= s assigns first, then panics for a negative s
						signedShift = true
						continue
					}
					break
				}
			}
		}
	}
}

func sameKey(a, b ssa.Value) bool {
	if a == b {
		return true
	}
	ca, ok1 := a.(*ssa.Const)
	cb, ok2 := b.(*ssa.Const)
	return ok1 && ok2 && types.Identical(ca.Type(), cb.Type()) && ca.Value != nil && cb.Value != nil && ca.Value.ExactString() == cb.Value.ExactString()
}

func isSignedShift(x ssa.Instruction) bool {
	y, ok := x.(*ssa.BinOp)
	return ok && (y.Op == token.SHL || y.Op == token.SHR) && !cannotPanic(x)
}

// cannotPanic reports whether x has no side effects and cannot panic.
func cannotPanic(x ssa.Instruction) bool {
	switch y := x.(type) {
	case *ssa.DebugRef:
		return true
	case *ssa.BinOp:
		switch y.Op {
		case token.QUO, token.REM:
			b, ok := y.Type().Underlying().(*types.Basic)
			return ok && b.Info()&(types.IsFloat|types.IsComplex) != 0
		case token.SHL, token.SHR:
			b, ok := y.Y.Type().Underlying().(*types.Basic)
			return ok && b.Info()&types.IsUnsigned != 0
		case token.EQL, token.NEQ:
			// An interface (also inside an array or struct) can hold an uncomparable
			// dynamic type: the comparison panics.
			return !containsInterface(y.X.Type(), 0)
		}
		return true
	case *ssa.UnOp:
		return y.Op == token.SUB || y.Op == token.XOR || y.Op == token.NOT
	case *ssa.Convert:
		_, fromBasic := y.X.Type().Underlying().(*types.Basic)
		_, toBasic := y.Type().Underlying().(*types.Basic)
		return fromBasic && toBasic && !isString(y.X.Type()) && !isString(y.Type())
	case *ssa.ChangeType, *ssa.Extract, *ssa.Field:
		return true
	}
	return false
}

// fusedLookup emits the lookup half of a fused pair: the slot of m[k].
func (f *funcGen) fusedLookup(v *ssa.Lookup, u *ssa.MapUpdate) {
	mt := mapTypeOf(v.X.Type())
	m := f.value(v.X)
	desc := f.typeDesc(v.X.Type())
	var slot string
	if fk, kv := f.fastMapKey(mt.Key(), v.Index); fk != "" {
		slot = f.rtcall("mapassign_fast"+fk, append([]string{desc, m}, kv...)...)
	} else {
		key := f.spill(f.value(v.Index), mt.Key())
		slot = f.rtcall("mapassign", desc, m, key)
	}
	f.fuseSlot[u] = slot
	f.vals[v] = f.load(slot, mt.Elem())
}

var _ = mlir.Ptr
