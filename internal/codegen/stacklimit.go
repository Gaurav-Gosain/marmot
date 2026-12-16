package codegen

import (
	"fmt"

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

// maxStackVar is the largest local variable, temporary or frame buffer
// kept on the stack on the target; larger ones go to the heap.
func (p *Program) maxStackVar() int64 { return stackLimitsFor(p.opts.GOARCH).objMax }
