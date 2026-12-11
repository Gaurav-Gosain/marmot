//go:build (marmot_web && wasip1) || (marmot && darwin && marmot_metal) || (marmot && linux && marmot_gpu)

package gpu

import (
	"fmt"
	"math"
	"unsafe"
)

// The arguments of a kernel as the GPU devices bind them: a slice as its
// bytes in a storage buffer, a value as a 4-byte word of the uniform buffer.

// sliceBytes returns the bytes of a kernel argument that is a slice.
func sliceBytes(a any) ([]byte, bool) {
	switch s := a.(type) {
	case []float32:
		return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(s))), 4*len(s)), true
	case []int32:
		return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(s))), 4*len(s)), true
	case []uint32:
		return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(s))), 4*len(s)), true
	}
	return nil, false
}

// word returns the 4 bytes of a kernel argument that is a value.
func word(a any) uint32 {
	switch v := a.(type) {
	case float32:
		return math.Float32bits(v)
	case int32:
		return uint32(v)
	case uint32:
		return v
	case bool:
		if v {
			return 1
		}
		return 0
	}
	panic(fmt.Sprintf("gpu: a kernel argument of type %T", a))
}
