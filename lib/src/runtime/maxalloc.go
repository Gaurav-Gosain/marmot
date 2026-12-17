//go:build !wasm

package runtime

// maxAlloc is the largest allocation, in bytes, as gc's maxAlloc on 64-bit
// targets (48-bit heap addresses, one bit kept).
const maxAlloc = 1 << 47
