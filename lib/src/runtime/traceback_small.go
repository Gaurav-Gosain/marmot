// The frames of a fatal panic's trace for MARMOT_WASM_SMALL=1: one line
// in place of the frames, so the pc table walk and the frame printing are
// left out of the module. Without the tag, traceback.go prints the frames.

//go:build marmot_small

package runtime

func printTraceback(fp uintptr) {
	printstring("\t(frames omitted: MARMOT_WASM_SMALL)\n")
}
