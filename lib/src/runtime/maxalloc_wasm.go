package runtime

// maxAlloc is the largest allocation, in bytes, on wasm, as gc's: linear
// memory holds at most 4 GiB. A uintptr is 8 bytes here and the C runtime's
// uintptr_t 4, so a larger size reached rt_alloc cut to 32 bits and came
// back as a smaller object (tests/wasm/bigsize).
const maxAlloc = 1 << 32

// allocBound is true where the C allocator's size is narrower than a
// uintptr: the C runtime's uintptr_t is 32 bits here.
const allocBound = true
