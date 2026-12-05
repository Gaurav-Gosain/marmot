// Package cpu holds hints to the processor. marmot compiles each hint to an
// instruction. gc compiles it to nothing, so the same source builds with go
// build. A hint never changes what a program computes.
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
