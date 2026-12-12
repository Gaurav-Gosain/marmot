// Package cpu holds hints to the processor and the byte dot products of
// quantized matrix kernels. marmot compiles each call to one or a few
// instructions. A hint never changes what a program computes.
//
// # Differences from Go
//
// The package is plain Go, so the same source builds with go build. With gc,
// Prefetch compiles to nothing and each dot product runs the loop of its Go
// body. marmot compiles Prefetch to one prefetch instruction on amd64 and
// arm64, and each dot product to a few vector instructions. Both compilers
// give the same results: the Go bodies define them.
package cpu

// The access that Prefetch prepares for.
const (
	Read  = 0
	Write = 1
)

// Prefetch asks the processor to load the cache line at addr before the
// program uses it. rw is Read or Write. locality says where to keep the
// line: 3 loads it into all cache levels, 2 into L2 and L3, 1 into L3 only,
// and 0 marks it for one use. rw and locality must be constants.
//
// addr is a plain address: compute it as
// uintptr(unsafe.Pointer(unsafe.SliceData(s))) plus a byte offset. It may
// be past the end of s, and it may be invalid: a prefetch never faults.
//
// On amd64 and arm64, marmot emits one prefetch instruction. On other
// architectures, and with gc, the call does nothing.
func Prefetch(addr uintptr, rw, locality int) {}

// Pause tells the processor that the goroutine is in a spin-wait loop,
// such as a loop that polls an atomic flag until another goroutine sets
// it. The processor can then save power, give the other hardware thread of
// the core more resources, and leave the loop sooner when the flag
// changes. Pause does not yield the goroutine to the scheduler.
//
// On amd64, marmot emits one PAUSE instruction, and on arm64 one YIELD
// instruction: the instructions that gc's runtime uses in its own spin
// loops (procyield). On other architectures, and with gc, the call does
// nothing.
func Pause() {}
