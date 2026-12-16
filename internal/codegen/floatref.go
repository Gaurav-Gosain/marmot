package codegen

import (
	"fmt"
	"go/types"
	"os"

	"golang.org/x/tools/go/ssa"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
)

// MARMOT_FLOATREF=1 (opt-in): on wasm, a Go function takes a struct or
// array parameter whose leaves are all floats (float32, float64, complex64,
// complex128) and that is larger than 32 bytes as a pointer to a copy the
// caller makes for the call. MARMOT_FLOATREF=all does the same on every
// target. LLVM otherwise splits such a parameter into one scalar per leaf
// (a Mat4 is 16 f32 parameters), and the callee must rebuild vectors from
// scalars before it can use SIMD: vec.Mat4.Mul ran at 0.7x with wasm
// simd128. From memory the callee loads whole vectors.
//
// The copy is a fresh stack slot of the caller, written just before the
// call and never written by the callee, which loads the whole value at
// entry and keeps it as a register value: the pointer is noalias,
// readonly, nocapture and dereferenceable. Go semantics stay those of a
// value parameter: a callee that writes or takes the address of the
// parameter works on its own copy (go/ssa makes it a local), and go and
// defer statements store their arguments by value and make the call later
// through a thunk, which makes its own copy.
//
// The rule depends only on the parameter type and the target, so every
// caller and callee agree, in separate builds too (the switch is part of
// the package keys). Functions that are C symbols keep the C ABI.
// wasmimport, wasmexport and C callbacks take no aggregates by value.
// The go dialect (GoDialect) does not use the rule.
//
// Two facts this rests on. The runtime never moves a goroutine stack (no
// copystack), so a pointer into the caller's frame stays valid for the
// call. On wasm the slot is address-taken and lives on the shadow stack in
// linear memory, which Asyncify and JSPI keep across a suspension. If
// stacks ever move, this ABI breaks. And the slot holds only floats, so the
// GC needs no scan story for it: keep the rule to float leaves, and do not
// widen it to structs with pointers without one.
//
// A call whose arguments include a slot of refArgs must never be a tail or
// musttail call: the slot belongs to the caller's frame. Codegen emits no
// tail calls; the musttail calls of the multiversion dispatchers (backend)
// forward their own incoming pointers, which is fine.
var optFloatRef = os.Getenv("MARMOT_FLOATREF")

// floatRefMin is the size above which a float aggregate parameter is
// passed by reference. At 32 bytes (Vec4d, Mat2d, two complex128) the
// value form wins: on amd64 it travels in two to four xmm registers, and
// the store and reload cost about 2x per call; on wasm it is even.
const floatRefMin = 32

// byRef reports whether a parameter of type t is passed by reference.
func (m *moduleGen) byRef(t types.Type) bool {
	if optFloatRef == "" || optFloatRef == "0" || m.p.opts.GoDialect {
		return false
	}
	if optFloatRef != "all" && m.p.opts.GOARCH != "wasm" {
		return false
	}
	switch t.Underlying().(type) {
	case *types.Struct, *types.Array:
	default:
		return false
	}
	if m.tm.isBig(t) || m.p.opts.Sizes.Sizeof(t) <= floatRefMin {
		return false
	}
	return floatLeaves(t)
}

// floatLeaves reports whether every leaf of t is a float or complex value
// (and t has at least one).
func floatLeaves(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Info()&(types.IsFloat|types.IsComplex) != 0
	case *types.Array:
		return u.Len() > 0 && floatLeaves(u.Elem())
	case *types.Struct:
		if u.NumFields() == 0 {
			return false
		}
		for fld := range u.Fields() {
			if !floatLeaves(fld.Type()) {
				return false
			}
		}
		return true
	}
	return false
}

// paramType is the LLVM type of a parameter of type t.
func (m *moduleGen) paramType(t types.Type) string {
	if m.byRef(t) {
		return tP
	}
	return m.tm.valType(t)
}

// refParamAttrs is the argument attribute list of a by-reference
// parameter of type t in a definition, or "".
func (m *moduleGen) refParamAttrs(t types.Type) string {
	if !m.byRef(t) {
		return ""
	}
	return fmt.Sprintf(" {llvm.noalias, llvm.noundef, llvm.readonly, llvm.nocapture, llvm.dereferenceable = %d : i64, llvm.align = %d : i64}",
		m.p.opts.Sizes.Sizeof(t), m.p.opts.Sizes.Alignof(t))
}

// sigParamTypes returns the Go types of sig's parameters as the LLVM
// signature lists them: the receiver first, when sig has one.
func sigParamTypes(sig *types.Signature) []types.Type {
	var ts []types.Type
	if r := sig.Recv(); r != nil {
		ts = append(ts, r.Type())
	}
	for v := range sig.Params().Variables() {
		ts = append(ts, v.Type())
	}
	return ts
}

// refArgs passes the arguments whose parameters are by reference (ts[i],
// the Go type of args[off+i]): each value goes to a fresh stack slot, and
// the slot is the argument. args is changed in place and returned.
func (f *funcGen) refArgs(ts []types.Type, args []string, off int) []string {
	for i, t := range ts {
		if !f.m.byRef(t) {
			continue
		}
		var slot string
		if f.frameFull(f.m.p.opts.Sizes.Sizeof(t)) != "" {
			slot = f.newObject(t)
		} else {
			slot = f.alloca(f.tm.memType(t), f.m.p.opts.Sizes.Alignof(t), f.m.p.opts.Sizes.Sizeof(t))
		}
		if src, ok := f.refPtr[args[off+i]]; ok {
			// A parameter of this function passed on (the $fv and $tfn
			// wrappers): a memcpy from the incoming pointer, which
			// memcpyopt forwards, so the slot and the copy go away.
			size := f.constInt(f.m.p.opts.Sizes.Sizeof(t), mlir.I64)
			f.emit("\"llvm.intr.memcpy\"(%s, %s, %s) <{isVolatile = false}> : (%s, %s, i64) -> ()", slot, src, size, mlir.Ptr, mlir.Ptr)
		} else {
			f.emit("llvm.store %s, %s {alignment = %d : i64} : %s, %s", args[off+i], slot, f.m.p.opts.Sizes.Alignof(t), f.tm.memType(t), mlir.Ptr)
		}
		args[off+i] = slot
	}
	return args
}

// loadRefParams makes the by-reference parameters of fn register values:
// one load of the whole value at entry.
func (f *funcGen) loadRefParams(fn *ssa.Function, argNames []string) {
	for i, p := range fn.Params {
		t := p.Type()
		if !f.m.byRef(t) {
			continue
		}
		mt := f.tm.memType(t)
		v := f.op("llvm.load %s {alignment = %d : i64} : %s -> %s", argNames[i], f.m.p.opts.Sizes.Alignof(t), mlir.Ptr, mt)
		f.vals[p] = v
		if f.refPtr == nil {
			f.refPtr = map[string]string{}
		}
		f.refPtr[v] = argNames[i]
	}
}
