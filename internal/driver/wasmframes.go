package driver

import "os"

// wasmFrames reports whether MARMOT_WASM_FRAMES asks for the wasm frame
// chain: =1 call sites, =fn function names only (the backend reads the
// value; the driver links the runtime half).
func wasmFrames() bool {
	v := os.Getenv("MARMOT_WASM_FRAMES")
	return v != "" && v != "0"
}
