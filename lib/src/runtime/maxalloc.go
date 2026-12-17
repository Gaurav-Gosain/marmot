//go:build !wasm

package runtime

// maxAlloc is the largest allocation, in bytes, as gc's maxAlloc on 64-bit
// targets (48-bit heap addresses, one bit kept).
const maxAlloc = 1 << 47

// allocBound is true where the C allocator's size is narrower than a
// uintptr (wasm): checkAllocSize then stops sizes it cannot take.
const allocBound = false
