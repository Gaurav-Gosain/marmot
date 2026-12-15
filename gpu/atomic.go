package gpu

import (
	"sync/atomic"
	"unsafe"
)

// Atomic operations that a kernel may call on an element of a slice
// parameter, as in old := gpu.AtomicAdd(&bins[k], 1). Each returns the
// value that the element had before, except AtomicStore (no result) and
// AtomicCompareAndSwap (whether it swapped). A kernel that uses atomics on
// a slice reads and writes that slice only with these functions.
//
// Memory order: relaxed. Within a launch, an atomic operation is atomic on
// its element only: it does not order other reads and writes of the
// kernel, as on WebGPU and Metal, which give no more. All writes of a
// launch are visible after the launch is done.
//
// On the GPU they are the device's atomic instructions. On the CPU device
// they are the functions of sync/atomic. AtomicMin, AtomicMax and AtomicXor
// are loops of compare and swap there.

// AtomicLoad returns *p.
func AtomicLoad[T int32 | uint32](p *T) T { return T(atomic.LoadUint32(atomicWord(p))) }

// AtomicStore sets *p to v.
func AtomicStore[T int32 | uint32](p *T, v T) { atomic.StoreUint32(atomicWord(p), uint32(v)) }

// AtomicAdd adds v to *p.
func AtomicAdd[T int32 | uint32](p *T, v T) (old T) {
	return T(atomic.AddUint32(atomicWord(p), uint32(v)) - uint32(v))
}

// AtomicSwap sets *p to v.
func AtomicSwap[T int32 | uint32](p *T, v T) (old T) {
	return T(atomic.SwapUint32(atomicWord(p), uint32(v)))
}

// AtomicAnd sets *p to *p & v.
func AtomicAnd[T int32 | uint32](p *T, v T) (old T) {
	return T(atomic.AndUint32(atomicWord(p), uint32(v)))
}

// AtomicOr sets *p to *p | v.
func AtomicOr[T int32 | uint32](p *T, v T) (old T) {
	return T(atomic.OrUint32(atomicWord(p), uint32(v)))
}

// AtomicXor sets *p to *p ^ v.
func AtomicXor[T int32 | uint32](p *T, v T) (old T) {
	for {
		o := atomic.LoadUint32(atomicWord(p))
		if atomic.CompareAndSwapUint32(atomicWord(p), o, o^uint32(v)) {
			return T(o)
		}
	}
}

// AtomicMin sets *p to min(*p, v).
func AtomicMin[T int32 | uint32](p *T, v T) (old T) {
	for {
		o := T(atomic.LoadUint32(atomicWord(p)))
		if o <= v || atomic.CompareAndSwapUint32(atomicWord(p), uint32(o), uint32(v)) {
			return o
		}
	}
}

// AtomicMax sets *p to max(*p, v).
func AtomicMax[T int32 | uint32](p *T, v T) (old T) {
	for {
		o := T(atomic.LoadUint32(atomicWord(p)))
		if o >= v || atomic.CompareAndSwapUint32(atomicWord(p), uint32(o), uint32(v)) {
			return o
		}
	}
}

// AtomicCompareAndSwap sets *p to new if *p is old, and reports whether it
// did.
func AtomicCompareAndSwap[T int32 | uint32](p *T, old, new T) (swapped bool) {
	return atomic.CompareAndSwapUint32(atomicWord(p), uint32(old), uint32(new))
}

// atomicWord is p as a pointer to the 32 bits of the element.
func atomicWord[T int32 | uint32](p *T) *uint32 { return (*uint32)(unsafe.Pointer(p)) }
