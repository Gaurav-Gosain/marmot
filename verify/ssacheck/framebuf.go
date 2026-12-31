package ssacheck

// Frame buffers (internal/codegen stackconv.go, MARMOT_STACKCONV, and concatbuf.go,
// MARMOT_CONCATBUF): string(b), []byte(s), a string sum and make([]T, n, m) whose result does not escape get a frame buffer when the data fits. The
// root is the Convert, the outer sum or the MakeSlice; its result must not outlive the function (the escape
// rules), and in a loop it must not reach a phi, so a value never outlives the iteration
// that filled the buffer.

import (
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// FrameBuffers checks the conversions and slices of fn whose data the compiler put in a
// frame buffer. It returns the number checked and a reason for each rejected one.
func FrameBuffers(fn *ssa.Function, vals []ssa.Value, env *Env) (int, []string) {
	c := &esc{env: env, running: map[sumKey]bool{}}
	var bad []string
	for _, v := range vals {
		in, ok := v.(ssa.Instruction)
		if !ok || in.Parent() != fn {
			bad = append(bad, fmt.Sprintf("%s: frame buffer for %s, not an instruction of the function", fn, v.Name()))
			continue
		}
		switch x := v.(type) {
		case *ssa.Convert:
			if !bytesConv(x) {
				bad = append(bad, fmt.Sprintf("%s: frame buffer for %s, which is not a string and byte slice conversion", fn, x.Name()))
				continue
			}
		case *ssa.MakeSlice:
		case *ssa.BinOp:
			if x.Op != token.ADD || !isString(x.Type()) {
				bad = append(bad, fmt.Sprintf("%s: frame buffer for %s, which is not a string sum", fn, x.Name()))
				continue
			}
		default:
			bad = append(bad, fmt.Sprintf("%s: frame buffer for %T %s", fn, v, v.Name()))
			continue
		}
		if why := c.leaks(v, onCycle(in.Block()), noResult); why != "" {
			bad = append(bad, fmt.Sprintf("%s: %s (%s) in a frame buffer, but %s", fn, v.Name(), v, why))
		}
	}
	return len(vals), bad
}

// bytesConv: x converts a string to a byte slice or back (not runes).
func bytesConv(x *ssa.Convert) bool {
	byteSlice := func(t types.Type) bool {
		s, ok := t.Underlying().(*types.Slice)
		if !ok {
			return false
		}
		b, ok := s.Elem().Underlying().(*types.Basic)
		return ok && b.Kind() == types.Byte
	}
	return isString(x.X.Type()) && byteSlice(x.Type()) || byteSlice(x.X.Type()) && isString(x.Type())
}
