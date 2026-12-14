package codegen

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
type stackLimits struct {
	goroutineUsable int64 // bytes of a goroutine stack that frames can use
	objMax          int64 // the largest object kept in a frame
}

const (
	nativeStackLimitObj = 64 << 10
	wasmGoroutineStack  = 64 << 10 // sched.c, RT_ARCH_WASM32
	wasmStackMargin     = 4 << 10  // arch_wasm32.c, RT_WASM_STACK_MARGIN
	wasmStackObjMax     = 4 << 10
)

func stackLimitsFor(goarch string) stackLimits {
	if goarch == "wasm" {
		return stackLimits{goroutineUsable: wasmGoroutineStack/2 - wasmStackMargin, objMax: wasmStackObjMax}
	}
	return stackLimits{goroutineUsable: 64 << 20, objMax: nativeStackLimitObj}
}

// maxStackVar is the largest local variable, temporary or frame buffer
// kept on the stack on the target; larger ones go to the heap.
func (p *Program) maxStackVar() int64 { return stackLimitsFor(p.opts.GOARCH).objMax }
