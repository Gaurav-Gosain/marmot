package target

// The wasm32 goroutine stack (runtime/core/src/sched.c) and the margin
// below its limit (arch_wasm32.c). The upper half of the stack is the
// Asyncify buffer, so frames share half of it less the margin.
const (
	WasmGoroutineStack = 64 << 10 // RT_ARCH_WASM32 g_stacksize
	WasmStackMargin    = 4 << 10  // RT_WASM_STACK_MARGIN
)

// WasmFrameMax is the most bytes that one function's frame may take on
// wasm32: a quarter of the stack that frames can use. Codegen
// (internal/codegen/stacklimit.go), the backend escape pass and the inliner
// keep frames under it; conform checks linked modules against it
// (internal/wasmfile.Frames).
func WasmFrameMax() int64 { return (WasmGoroutineStack/2 - WasmStackMargin) / 4 }
