//go:build marmot && linux && marmot_gpu

package gpu

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"unsafe"
)

// The CUDA device of a marmot build -gpu. The compiler compiles each kernel
// func to PTX and registers it under the kernel's function (lowerGpuKernels
// in the backend). A launch copies the slice arguments to device memory,
// runs the PTX, and copies back the slices the kernel writes. A kernel
// without PTX, or a device that cannot load it or allocate its buffers,
// runs on the CPU device.

//go:linkname rt_gpu_available rt_gpu_available
func rt_gpu_available() int32

//go:linkname rt_gpu_kernel_find rt_gpu_kernel_find
//go:noescape
func rt_gpu_kernel_find(fv unsafe.Pointer, image *uintptr, n *uintptr, entry, checks *unsafe.Pointer) int32

//go:linkname rt_gpu_module rt_gpu_module
func rt_gpu_module(image, n uintptr) uintptr

//go:linkname rt_gpu_function rt_gpu_function
func rt_gpu_function(mod uintptr, name unsafe.Pointer) uintptr

//go:linkname rt_gpu_global rt_gpu_global
//go:noescape
func rt_gpu_global(mod uintptr, name unsafe.Pointer, size *uintptr) uintptr

//go:linkname rt_gpu_alloc rt_gpu_alloc
func rt_gpu_alloc(n uintptr) uintptr

//go:linkname rt_gpu_free rt_gpu_free
func rt_gpu_free(d, n uintptr)

//go:linkname rt_gpu_copy_in rt_gpu_copy_in
//go:noescape
func rt_gpu_copy_in(d uintptr, host unsafe.Pointer, n uintptr) int32

//go:linkname rt_gpu_copy_out rt_gpu_copy_out
//go:noescape
func rt_gpu_copy_out(host unsafe.Pointer, d uintptr, n uintptr) int32

//go:linkname rt_gpu_launch3 rt_gpu_launch3
//go:noescape
func rt_gpu_launch3(fn uintptr, gx, gy, gz, bx, by, bz, shared uint32, args *uint64, nargs int32) int32

//go:linkname rt_gpu_sync rt_gpu_sync
func rt_gpu_sync() int32

// platformDevice is the CUDA device, or nil without a GPU, with MARMOT_GPU=0,
// and in a -race build (whose CPU device lets the race detector check the
// kernels).
func platformDevice() *Device {
	if raceEnabled || rt_gpu_available() == 0 {
		return nil
	}
	return &Device{name: "cuda", be: &cudaBackend{kernels: map[unsafe.Pointer]*cudaKernel{}}}
}

// gpuTrace: MARMOT_GPUTRACE=1 prints one line per launch, as the runtime
// does for loops: "gpu: kernel NAME on the GPU" or "... on the CPU: why".
var gpuTrace = os.Getenv("MARMOT_GPUTRACE") == "1"

func trace(name, where string) {
	if gpuTrace {
		fmt.Fprintf(os.Stderr, "gpu: kernel %s on the %s\n", name, where)
	}
}

type cudaBackend struct {
	mu      sync.Mutex
	kernels map[unsafe.Pointer]*cudaKernel // by code pointer; nil: no PTX, or it did not load
}

// cudaKernel is a kernel's PTX, loaded.
type cudaKernel struct {
	fn     uintptr  // the entry
	fault  uintptr  // the device address of its fault word
	checks []string // the check table: the position of fault word k is checks[k-1]
}

// cstring is the C string at p.
func cstring(p unsafe.Pointer) string {
	n := 0
	for *(*byte)(unsafe.Add(p, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(p), n))
}

// kernel returns the loaded PTX of the kernel function fn, or nil.
func (c *cudaBackend) kernel(fn any) *cudaKernel {
	if fn == nil {
		return nil
	}
	// A func value is a pointer to its closure, whose first word is the
	// code pointer (the PTX's key).
	clo := (*[2]unsafe.Pointer)(unsafe.Pointer(&fn))[1]
	if clo == nil {
		return nil
	}
	code := *(*unsafe.Pointer)(clo)
	c.mu.Lock()
	defer c.mu.Unlock()
	if k, ok := c.kernels[code]; ok {
		return k
	}
	c.kernels[code] = nil
	var (
		image, n      uintptr
		entry, checks unsafe.Pointer
	)
	if rt_gpu_kernel_find(code, &image, &n, &entry, &checks) == 0 {
		return nil
	}
	mod := rt_gpu_module(image, n)
	if mod == 0 {
		return nil
	}
	k := &cudaKernel{fn: rt_gpu_function(mod, entry)}
	name := "marmot_gpu_fault\x00"
	k.fault = rt_gpu_global(mod, unsafe.Pointer(unsafe.StringData(name)), nil)
	if k.fn == 0 || k.fault == 0 {
		return nil
	}
	if t := cstring(checks); t != "" {
		k.checks = strings.Split(t, ";")
	}
	c.kernels[code] = k
	return k
}

func (c *cudaBackend) launch(info *Info, fn any, grid Grid, block Block, args []any, run func(Thread)) <-chan struct{} {
	name := "kernel"
	if info != nil {
		name = info.Name
	}
	k := c.kernel(fn)
	if k == nil {
		trace(name, "CPU: it has no PTX that loads")
		return cpuBackend{}.launch(info, fn, grid, block, args, run)
	}
	type buffer struct {
		d, n    uintptr
		host    []byte
		written bool
	}
	var (
		bufs  []buffer
		words []uint64
	)
	free := func() {
		for _, b := range bufs {
			rt_gpu_free(b.d, b.n)
		}
	}
	for i, a := range args {
		data, ok := sliceBytes(a)
		if !ok {
			words = append(words, uint64(word(a)))
			continue
		}
		b := buffer{n: uintptr(max(len(data), 4)), host: data, written: info == nil || i >= len(info.Params) || info.Params[i].Written}
		b.d = rt_gpu_alloc(b.n)
		if b.d == 0 {
			free()
			trace(name, "CPU: no device memory")
			return cpuBackend{}.launch(info, fn, grid, block, args, run)
		}
		bufs = append(bufs, b)
		if len(data) > 0 && rt_gpu_copy_in(b.d, unsafe.Pointer(unsafe.SliceData(data)), uintptr(len(data))) != 0 {
			free()
			panic(fmt.Sprintf("gpu: kernel %s: the copy to the GPU failed", name))
		}
		n := uint64(len(data) / 4)
		words = append(words, uint64(b.d), n, n)
	}
	defer free()
	var zero uint32
	if rt_gpu_copy_in(k.fault, unsafe.Pointer(&zero), 4) != 0 {
		panic(fmt.Sprintf("gpu: kernel %s: the copy to the GPU failed", name))
	}
	g, b := dims(grid, block)
	var w0 *uint64
	if len(words) > 0 {
		w0 = &words[0]
	}
	trace(name, "GPU")
	if rt_gpu_launch3(k.fn, g.X, g.Y, g.Z, b.X, b.Y, b.Z, 0, w0, int32(len(words))) != 0 || rt_gpu_sync() != 0 {
		panic(fmt.Sprintf("gpu: kernel %s failed on the GPU", name))
	}
	for _, b := range bufs {
		if b.written && len(b.host) > 0 && rt_gpu_copy_out(unsafe.Pointer(unsafe.SliceData(b.host)), b.d, uintptr(len(b.host))) != 0 {
			panic(fmt.Sprintf("gpu: kernel %s: the copy from the GPU failed", name))
		}
	}
	var f uint32
	if rt_gpu_copy_out(unsafe.Pointer(&f), k.fault, 4) != 0 {
		panic(fmt.Sprintf("gpu: kernel %s: the copy from the GPU failed", name))
	}
	if f > 0 {
		at := "?"
		if int(f) <= len(k.checks) {
			at = k.checks[f-1]
		}
		panic(fmt.Sprintf("gpu: kernel %s: index out of range or division by zero at %s", name, at))
	}
	return closed
}
