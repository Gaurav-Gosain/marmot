//go:build (marmot_web && wasip1) || (marmot && darwin && marmot_metal) || (marmot && linux && marmot_gpu) || (marmot && linux && marmot_vulkan && !marmot_gpu)

package gpu

import (
	"bytes"
	"fmt"
	"math"
	"os"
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

// cString is the NUL-terminated string at the start of b.
func cString(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

// bindings is the number of bindings of the kernel's module: one past the
// largest.
func (info *Info) bindings() int {
	n := max(info.Uniform, info.Err) + 1
	for _, p := range info.Params {
		n = max(n, p.Binding+1)
	}
	return n
}

// gpuTrace: MARMOT_GPUTRACE=1 prints one line per launch, as the runtime
// does for loops: "gpu: kernel NAME on the GPU" or "... on the CPU: why".
var gpuTrace = os.Getenv("MARMOT_GPUTRACE") == "1"

func trace(name, where string) {
	if gpuTrace {
		fmt.Fprintf(os.Stderr, "gpu: kernel %s on the %s\n", name, where)
	}
}
