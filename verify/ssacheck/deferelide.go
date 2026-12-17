package ssacheck

// Defer record elision (internal/codegen panics.go deferRecordNeeded, opendefer.go noRec): an
// open-coded defer frame drops its _defer record when nothing that runs while a deferred call
// is pending can panic or call Goexit. Without the record, a panic does not find the pending
// calls, so they do not run. This checker decides "cannot panic" again with its own
// allowlist, which is smaller than the frontend's rules where a rule is hard to argue:
//
//	accept    a frame where every instruction (outside the recover block) and every deferred
//	          call is on the allowlist below
//	reject    anything else: an instruction that is not on the list, an interface method
//	          call, a call through a func value or to a function without a body, a callee
//	          that defers (its deferred calls can panic) or is recursive, a deferred builtin
//
// The allowlist, with the reason each entry cannot panic:
//
//	Alloc                 allocating never panics. A huge allocation is a fatal error, not
//	                      a panic, and defers do not run for it in gc either. make([]T, n)
//	                      with constant n is new([n]T)[:]: its Slice is not on the list.
//	Jump If Return Phi RunDefers DebugRef Defer
//	                      control flow and bookkeeping. A Defer only saves the call: the
//	                      callee and arguments are evaluated by earlier instructions.
//	Extract Field ChangeType ChangeInterface MakeInterface MakeClosure MakeMap
//	                      value moves and allocations. make(map, n) ignores a hint that is
//	                      negative or too large.
//	Convert               a conversion between non-parameter types: numbers, strings,
//	                      []byte and []rune, unsafe.Pointer and uintptr. Slice to array
//	                      conversions are other instructions.
//	UnOp ! - ^            arithmetic. <-ch never panics either.
//	UnOp * and Store      through a pointer that cannot be nil (below).
//	FieldAddr             of a pointer that cannot be nil.
//	IndexAddr             of a non-nil pointer to an array, with a constant index in range.
//	BinOp                 + - * & | ^ &^ < <= > >= on any operands; / and % on integers
//	                      with a non-zero constant divisor, and on floats and complex
//	                      numbers; << and >> by a constant or unsigned count; == and !=
//	                      when neither operand's type can hold an interface value (a
//	                      comparison of uncomparable dynamic types panics), or when one
//	                      operand is the constant nil.
//	Call of a builtin     len cap copy min max real imag complex print println.
//	Call of a function    a static callee with a body, no defers, on no cycle of calls,
//	                      whose own instructions pass this list. Its parameters cannot be
//	                      nil where the caller's arguments cannot.
//
// A pointer cannot be nil when it is an Alloc, a Global, a Function, a MakeClosure, a
// FieldAddr or IndexAddr (the instruction itself panics before a nil result), a ChangeType
// of such a pointer, a slice to array pointer conversion with a non-zero length (the
// conversion panics on a shorter slice, and a slice of length 1 or more has a non-nil
// pointer), or a parameter the caller passes such a pointer for.

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// DeferElide checks a frame whose defer record the compiler dropped: defers are the
// frame's open-coded defer statements. It returns 1 and the reasons for a reject.
func DeferElide(fn *ssa.Function, defers []*ssa.Defer) (int, []string) {
	c := &elideCheck{memo: map[elideKey]string{}}
	var bad []string
	for _, b := range fn.Blocks {
		if b == fn.Recover {
			continue
		}
		for _, in := range b.Instrs {
			if why := c.instr(in, nil); why != "" {
				bad = append(bad, fmt.Sprintf("%s: frame has no defer record, but %s may panic: %s", fn, describe(in), why))
			}
		}
	}
	for _, d := range defers {
		if why := c.deferred(d); why != "" {
			bad = append(bad, fmt.Sprintf("%s: frame has no defer record, but the deferred call at block %d may panic: %s", fn, d.Block().Index, why))
		}
	}
	return 1, bad
}

type elideKey struct {
	fn   *ssa.Function
	mask string
}

type elideCheck struct {
	memo map[elideKey]string // "" cannot panic; else why. inProgress while being decided
}

const inProgress = "recursive call"

func describe(in ssa.Instruction) string {
	if v, ok := in.(ssa.Value); ok {
		return fmt.Sprintf("%s = %s", v.Name(), in)
	}
	return in.String()
}

// deferred checks one deferred call: a static function or a closure without arguments,
// whose body passes the list.
func (c *elideCheck) deferred(d *ssa.Defer) string {
	call := &d.Call
	if call.IsInvoke() {
		return "an interface method call"
	}
	switch v := call.Value.(type) {
	case *ssa.Function:
		return c.callee(v, call.Args, nil)
	case *ssa.MakeClosure:
		fn, ok := v.Fn.(*ssa.Function)
		if !ok || len(call.Args) > 0 {
			return "a closure with arguments"
		}
		var known map[ssa.Value]bool
		for i, b := range v.Bindings {
			if nonNilPtr(b, nil) {
				if known == nil {
					known = map[ssa.Value]bool{}
				}
				known[fn.FreeVars[i]] = true
			}
		}
		return c.body(fn, known)
	case *ssa.Builtin:
		return "a deferred builtin " + v.Name()
	}
	return "a call through a func value"
}

// callee decides whether calling fn with args can panic. known holds the caller's values
// that cannot be nil.
func (c *elideCheck) callee(fn *ssa.Function, args []ssa.Value, known map[ssa.Value]bool) string {
	if len(fn.Blocks) == 0 {
		return fn.String() + " has no body"
	}
	if fn.Recover != nil {
		return fn.String() + " defers calls"
	}
	inner := map[ssa.Value]bool{}
	mask := make([]byte, len(fn.Params))
	for i, p := range fn.Params {
		mask[i] = '0'
		if i < len(args) && nonNilPtr(args[i], known) {
			inner[p] = true
			mask[i] = '1'
		}
	}
	k := elideKey{fn, string(mask)}
	if why, ok := c.memo[k]; ok {
		return why
	}
	c.memo[k] = inProgress
	why := c.body(fn, inner)
	if why != "" && why != inProgress {
		why = fn.String() + ": " + why
	}
	c.memo[k] = why
	return why
}

// body checks every instruction of fn.
func (c *elideCheck) body(fn *ssa.Function, known map[ssa.Value]bool) string {
	if len(fn.Blocks) == 0 {
		return fn.String() + " has no body"
	}
	if fn.Recover != nil {
		return fn.String() + " defers calls"
	}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			if why := c.instr(in, known); why != "" {
				return describe(in) + ": " + why
			}
		}
	}
	return ""
}

// instr returns "" when in cannot panic or call Goexit, else why it may.
func (c *elideCheck) instr(in ssa.Instruction, known map[ssa.Value]bool) string {
	switch x := in.(type) {
	case *ssa.Alloc, *ssa.Jump, *ssa.If, *ssa.Return, *ssa.Phi, *ssa.RunDefers, *ssa.DebugRef, *ssa.Defer,
		*ssa.Extract, *ssa.Field, *ssa.ChangeType, *ssa.ChangeInterface, *ssa.MakeInterface,
		*ssa.MakeClosure, *ssa.MakeMap:
		return ""
	case *ssa.Convert:
		if isTypeParam(x.Type()) || isTypeParam(x.X.Type()) {
			return "a conversion of a type parameter"
		}
		return ""
	case *ssa.UnOp:
		if x.Op == token.MUL && !nonNilPtr(x.X, known) {
			return "a load through a pointer that can be nil"
		}
		return ""
	case *ssa.Store:
		if !nonNilPtr(x.Addr, known) {
			return "a store through a pointer that can be nil"
		}
		return ""
	case *ssa.FieldAddr:
		if !nonNilPtr(x.X, known) {
			return "a field address of a pointer that can be nil"
		}
		return ""
	case *ssa.IndexAddr:
		return indexAddrSafe(x, known)
	case *ssa.BinOp:
		return binOpSafe(x)
	case *ssa.Call:
		call := &x.Call
		if call.IsInvoke() {
			return "an interface method call"
		}
		if b, ok := call.Value.(*ssa.Builtin); ok {
			switch b.Name() {
			case "len", "cap", "copy", "min", "max", "real", "imag", "complex", "print", "println":
				return ""
			}
			return "the builtin " + b.Name()
		}
		fn := call.StaticCallee()
		if fn == nil {
			return "a call through a func value"
		}
		return c.callee(fn, call.Args, known)
	}
	return "not on the allowlist"
}

func indexAddrSafe(x *ssa.IndexAddr, known map[ssa.Value]bool) string {
	pt, ok := x.X.Type().Underlying().(*types.Pointer)
	if !ok {
		return "an index of a slice"
	}
	at, ok := pt.Elem().Underlying().(*types.Array)
	if !ok {
		return "an index of a non-array pointer"
	}
	if !nonNilPtr(x.X, known) {
		return "an index through a pointer that can be nil"
	}
	k, ok := x.Index.(*ssa.Const)
	if !ok || k.Value == nil || k.Value.Kind() != constant.Int {
		return "an index that is not a constant"
	}
	i, exact := constant.Int64Val(k.Value)
	if !exact || i < 0 || i >= at.Len() {
		return "a constant index out of range"
	}
	return ""
}

func binOpSafe(x *ssa.BinOp) string {
	switch x.Op {
	case token.ADD, token.SUB, token.MUL, token.AND, token.OR, token.XOR, token.AND_NOT,
		token.LSS, token.LEQ, token.GTR, token.GEQ:
		return ""
	case token.QUO, token.REM:
		b, ok := x.Type().Underlying().(*types.Basic)
		if !ok {
			return "a division of a non-basic type"
		}
		if b.Info()&types.IsInteger == 0 {
			return ""
		}
		k, ok := x.Y.(*ssa.Const)
		if !ok || k.Value == nil || constant.Sign(k.Value) == 0 {
			return "an integer division by a value that can be zero"
		}
		return ""
	case token.SHL, token.SHR:
		if _, ok := x.Y.(*ssa.Const); ok {
			return ""
		}
		if b, ok := x.Y.Type().Underlying().(*types.Basic); ok && b.Info()&types.IsUnsigned != 0 {
			return ""
		}
		return "a shift by a signed count that can be negative"
	case token.EQL, token.NEQ:
		if isNilConst(x.X) || isNilConst(x.Y) {
			return ""
		}
		if mayHoldInterface(x.X.Type(), 0) {
			return "a comparison that can compare interface values"
		}
		return ""
	}
	return "an unknown operator"
}

func isNilConst(v ssa.Value) bool {
	k, ok := v.(*ssa.Const)
	return ok && k.Value == nil
}

func isTypeParam(t types.Type) bool {
	_, ok := t.(*types.TypeParam)
	return ok
}

// mayHoldInterface reports whether comparing values of type t can compare interface values.
func mayHoldInterface(t types.Type, depth int) bool {
	if depth > 32 || isTypeParam(t) {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Interface:
		return true
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if mayHoldInterface(u.Field(i).Type(), depth+1) {
				return true
			}
		}
	case *types.Array:
		return mayHoldInterface(u.Elem(), depth+1)
	}
	return false
}

// nonNilPtr reports whether the pointer v cannot be nil where it is used.
func nonNilPtr(v ssa.Value, known map[ssa.Value]bool) bool {
	for range 16 {
		if known[v] {
			return true
		}
		switch x := v.(type) {
		case *ssa.Alloc, *ssa.Global, *ssa.Function, *ssa.MakeClosure, *ssa.FieldAddr, *ssa.IndexAddr:
			return true
		case *ssa.ChangeType:
			v = x.X
			continue
		case *ssa.SliceToArrayPointer:
			pt, ok := x.Type().Underlying().(*types.Pointer)
			if !ok {
				return false
			}
			at, ok := pt.Elem().Underlying().(*types.Array)
			return ok && at.Len() > 0
		}
		return false
	}
	return false
}
