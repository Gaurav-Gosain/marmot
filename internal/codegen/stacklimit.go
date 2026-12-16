package codegen

import (
	"fmt"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/Gaurav-Gosain/marmot/internal/target"
)

// Stack limits by target. A value kept in a stack frame must fit the stack
// of every goroutine that may run the function, and the compiler cannot
// know which goroutine that is: the table holds, for each target, the part
// of a goroutine stack that frames can use (runtime defaults, before
// MARMOT_STACKSIZE or debug.SetMaxStack) and the largest single object
// that codegen keeps in a frame. Every size check that decides between a
// frame slot and the heap reads objMax through maxStackVar.
//
// Native goroutines reserve 64 MiB (runtime/core/src/sched.c g_stacksize;
// 1 MiB when that mapping fails) and the main goroutine 1 GiB: 64 KiB
// objects are safe, as in gc.
//
// A wasm32 goroutine stack is 64 KiB (sched.c), and its upper half is the
// Asyncify buffer (arch_wasm32.c), so frames share 32 KiB less the
// context and RT_WASM_STACK_MARGIN (4 KiB). One 64 KiB object overflowed
// it on its own (mutexprof_order: a 64 KiB runtime.Stack buffer that the
// escape tags proved local). objMax is 4 KiB, a seventh of the usable
// stack, so a call chain can hold several frames with such an object.
// TestStackLimitsFitRuntime reads the C constants and fails when the
// runtime stack shrinks below what this table assumes.
//
// frameMax bounds the bytes of objects that the backend escape pass
// (go-escape, go dialect) moves into one frame. On wasm32 it is a quarter of
// the usable stack; the backend's own defaults (8 KiB per object, 64 KiB per
// frame) hold elsewhere, so native output does not change.
type stackLimits struct {
	goroutineUsable int64 // bytes of a goroutine stack that frames can use
	objMax          int64 // the largest object kept in a frame
	frameMax        int64 // the most bytes of moved objects per frame (backend)
	// frameTotal bounds the bytes of objects and big temporaries that
	// codegen gives slots in one frame (frameFull); 0 means no bound. Only
	// wasm32 has one, so native output does not change.
	frameTotal int64
}

const (
	nativeStackLimitObj = 64 << 10
	wasmGoroutineStack  = target.WasmGoroutineStack
	wasmStackMargin     = target.WasmStackMargin
	wasmStackObjMax     = 4 << 10
)

func stackLimitsFor(goarch string) stackLimits {
	if goarch == "wasm" {
		usable := int64(wasmGoroutineStack/2 - wasmStackMargin)
		return stackLimits{goroutineUsable: usable, objMax: wasmStackObjMax, frameMax: target.WasmFrameMax(), frameTotal: target.WasmFrameMax()}
	}
	return stackLimits{goroutineUsable: 64 << 20, objMax: nativeStackLimitObj, frameMax: backendFrameMax}
}

// The defaults of the go-escape pass options (backend Passes.td).
const (
	backendObjMax   = 8 << 10
	backendFrameMax = 64 << 10
)

// moduleAttrs is the attribute list of the module line: the backend escape
// budgets when the target needs less than the backend defaults, else "".
func (p *Program) moduleAttrs() string {
	if !p.opts.GoDialect {
		return ""
	}
	l := stackLimitsFor(p.opts.GOARCH)
	obj := min(l.objMax, backendObjMax)
	if obj == backendObjMax && l.frameMax >= backendFrameMax {
		return ""
	}
	return fmt.Sprintf(" attributes {go.stack_object_max = %d : i64, go.stack_frame_max = %d : i64}", obj, min(l.frameMax, backendFrameMax))
}

// frameFull returns why an object or temporary of size bytes does not get a
// slot in this frame ("" when it does): on a target with a frame total, the
// slots made so far and this one do not fit. It only checks: alloca counts
// every slot it makes, so the count holds the slots of a few words too
// (spills, defer records, call argument copies).
func (f *funcGen) frameFull(size int64) string {
	max := stackLimitsFor(f.m.p.opts.GOARCH).frameTotal
	if max == 0 {
		return ""
	}
	if f.frameUsed+frameSlot(size) > max {
		return fmt.Sprintf("the frame is full (%d bytes of slots already, the limit is %d)", f.frameUsed, max)
	}
	return ""
}

// frameSlot is the bytes a slot of size bytes takes in a wasm32 frame: LLVM
// gives every stack object a 16-byte aligned place there (wasm frames read
// back as the sum of the slots rounded up to 16, tests/wasm/frames).
func frameSlot(size int64) int64 { return (size + 15) &^ 15 }

// callResultSlots is the bytes of frame that calls in fn take for their
// results on a target with a frame total. A call whose result is an
// aggregate in registers (a string, a slice, an interface, several results,
// a struct or array that is not big) returns it through a slot in the
// caller's frame (wasm32 has no multivalue in marmot's output), one slot
// per call site at -O0. Results over 256 bytes share one slot per type
// (the backend's sretBigResults). The calls are those of fn's SSA and the
// runtime calls that codegen makes for other instructions (concatstring2,
// intstring, growslice, mapaccess2 and the rest): any instruction with an
// aggregate value that is not a plain extract, field, index, phi, load or
// conversion of a value in hand counts as one. They are counted before any
// object, so the objects go to the heap when calls leave too little room.
// eq_matrix's eq_string_63 took 128 bytes over the limit with eight
// uncounted runtime string results.
func (f *funcGen) callResultSlots(fn *ssa.Function) int64 {
	if stackLimitsFor(f.m.p.opts.GOARCH).frameTotal == 0 {
		return 0
	}
	var n int64
	shared := map[string]bool{}
	slot := func(t types.Type) {
		vt := f.tm.valType(t)
		if !strings.HasPrefix(vt, "!llvm.struct") && !strings.HasPrefix(vt, "!llvm.array") {
			return
		}
		var size int64
		if tup, ok := t.(*types.Tuple); ok {
			vars := make([]*types.Var, tup.Len())
			for i := range vars {
				vars[i] = types.NewVar(token.NoPos, nil, fmt.Sprintf("r%d", i), tup.At(i).Type()) // results may share a name ("")
			}
			size = f.m.p.opts.Sizes.Sizeof(types.NewStruct(vars, nil)) // Sizeof of a tuple is not its layout
		} else {
			size = f.m.p.opts.Sizes.Sizeof(t)
		}
		if size > bigValueSize {
			if shared[vt] {
				return
			}
			shared[vt] = true
		}
		n += frameSlot(size)
	}
	for _, b := range fn.Blocks {
		for _, in := range b.Instrs {
			switch x := in.(type) {
			case *ssa.Call:
				if sig := x.Call.Signature(); sig != nil && sig.Results().Len() > 0 {
					slot(sig.Results())
				}
			case *ssa.Extract, *ssa.Field, *ssa.Index, *ssa.Phi, *ssa.ChangeType, *ssa.Slice, *ssa.MakeInterface:
			case *ssa.UnOp:
				if x.Op == token.ARROW { // chanrecv, chanrecv2
					slot(x.Type())
				}
			case ssa.Value:
				slot(x.Type())
			}
		}
	}
	return n
}

// maxStackVar is the largest local variable, temporary or frame buffer
// kept on the stack on the target; larger ones go to the heap.
func (p *Program) maxStackVar() int64 { return stackLimitsFor(p.opts.GOARCH).objMax }
