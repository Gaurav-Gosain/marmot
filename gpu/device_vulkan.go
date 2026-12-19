//go:build marmot && linux && marmot_vulkan && !marmot_gpu

package gpu

import (
	"encoding/binary"
	"fmt"
	"os"
	"sync"
	"unsafe"
)

// The Vulkan device of the runtime (runtime/core/gpu/vulkan.c). Pipelines
// and buffers are C pointers, passed as uintptr.

//go:linkname rt_vk_available rt_vk_available
func rt_vk_available() int32

//go:linkname rt_vk_why rt_vk_why
func rt_vk_why(out unsafe.Pointer, len int32)

//go:linkname rt_vk_props rt_vk_props
func rt_vk_props(out unsafe.Pointer, name unsafe.Pointer, namelen int32) int32

//go:linkname rt_vk_pipeline rt_vk_pipeline
func rt_vk_pipeline(code unsafe.Pointer, nbytes uintptr, kinds unsafe.Pointer, nkinds int32, bx, by, bz uint32, err unsafe.Pointer, errlen int32) uintptr

//go:linkname rt_vk_release_pipeline rt_vk_release_pipeline
func rt_vk_release_pipeline(p uintptr)

//go:linkname rt_vk_buffer rt_vk_buffer
func rt_vk_buffer(bytes uintptr) uintptr

//go:linkname rt_vk_contents rt_vk_contents
func rt_vk_contents(buf uintptr) unsafe.Pointer

//go:linkname rt_vk_release_buffer rt_vk_release_buffer
func rt_vk_release_buffer(buf uintptr)

//go:linkname rt_vk_launch rt_vk_launch
func rt_vk_launch(p uintptr, gx, gy, gz uint32, bufs unsafe.Pointer, nbufs int32, err unsafe.Pointer, errlen int32) int32

// platformDevice is the GPU through Vulkan, or nil when there is none, it
// lacks what the kernels need (vulkan.c), or MARMOT_GPU=0.
func platformDevice() *Device {
	// A -race build runs kernels on the CPU device, so the race detector
	// checks every thread (race.go), as on CUDA and Metal.
	if raceEnabled {
		return nil
	}
	if rt_vk_available() == 0 {
		// A device the user named that is not there gets one line, as a
		// kernel Metal cannot compile does; the default search stays quiet.
		if os.Getenv("MARMOT_GPU_VULKAN_DEVICE") != "" {
			why := make([]byte, 256)
			rt_vk_why(unsafe.Pointer(&why[0]), int32(len(why)))
			if s := cString(why); s != "" {
				fmt.Fprintf(os.Stderr, "gpu: kernels run on the CPU: %s\n", s)
			}
		}
		return nil
	}
	var props [7]uint32
	name := make([]byte, 256)
	rt_vk_props(unsafe.Pointer(&props[0]), unsafe.Pointer(&name[0]), int32(len(name)))
	return &Device{name: "vulkan", be: &vulkanBackend{
		denorm:  props[0]&1 != 0,
		maxBlk:  props[1],
		maxDim:  [3]uint32{props[2], props[3], props[4]},
		maxGrid: [2]uint32{props[5], props[6]},
		pipes:   map[vkKey]uintptr{},
		cpu:     map[*Info]bool{},
	}}
}

// vulkanBackend runs kernels as Vulkan compute pipelines, made from the
// kernel's SPIR-V on first use with each block size. A kernel whose SPIR-V
// the driver rejects runs on the CPU device, with one "gpu: kernel ...
// runs on the CPU" line, as on Metal.
type vulkanBackend struct {
	denorm  bool      // the device keeps 32-bit subnormals when asked to
	maxBlk  uint32    // the largest block, in threads
	maxDim  [3]uint32 // the largest block in x, y and z
	maxGrid [2]uint32 // the largest grid in x and y, in blocks

	mu    sync.Mutex // the maps, and each launch (vulkan.c has one queue)
	pipes map[vkKey]uintptr
	cpu   map[*Info]bool // kernels the driver rejects
}

type vkKey struct {
	info       *Info
	bx, by, bz uint32
}

// Execution modes and capabilities that the device code adds to a module.
const (
	spvOpCapability    = 17
	spvOpExecutionMode = 16
	spvDenormPreserve  = 4459 // the execution mode; the capability is 4464
	spvSignedZeroMode  = 4461
)

// withDenorm is the module code with the DenormPreserve capability and
// execution mode for 32-bit floats, after the SignedZeroInfNanPreserve
// mode that marmot gen writes. marmot gen leaves it out: not every device
// has it, and a module must not ask for a mode its device lacks.
func withDenorm(code []uint32) []uint32 {
	out := make([]uint32, 0, len(code)+6)
	out = append(out, code[:5]...) // the header
	out = append(out, 2<<16|spvOpCapability, 4464)
	for i := 5; i < len(code); {
		n := int(code[i] >> 16)
		if n == 0 || i+n > len(code) {
			return code // not a module: the driver reports it
		}
		out = append(out, code[i:i+n]...)
		if code[i]&0xffff == spvOpExecutionMode && n == 4 && code[i+2] == spvSignedZeroMode {
			out = append(out, 4<<16|spvOpExecutionMode, code[i+1], spvDenormPreserve, 32)
		}
		i += n
	}
	return out
}

// pipeline is the compute pipeline of the kernel for the block b, or 0
// when the driver rejects its SPIR-V (reported once). The caller holds mu.
func (v *vulkanBackend) pipeline(info *Info, b Dim) uintptr {
	key := vkKey{info, b.X, b.Y, b.Z}
	if p := v.pipes[key]; p != 0 || v.cpu[info] {
		return p
	}
	code := make([]uint32, len(info.SPIRV)/4)
	for i := range code {
		code[i] = binary.LittleEndian.Uint32([]byte(info.SPIRV[4*i:]))
	}
	if v.denorm {
		code = withDenorm(code)
	}
	if os.Getenv("MARMOT_GPU_FAULT") == "badspirv" && len(code) > 0 { // tests: the driver rejects the module
		code[0] = 0
	}
	kinds := make([]uint8, info.bindings())
	for _, p := range info.Params {
		if p.Binding >= 0 {
			kinds[p.Binding] = 1
		}
	}
	if info.Err >= 0 {
		kinds[info.Err] = 1
	}
	if info.Uniform >= 0 {
		kinds[info.Uniform] = 2
	}
	msg := make([]byte, 1024)
	p := rt_vk_pipeline(unsafe.Pointer(&code[0]), uintptr(4*len(code)), unsafe.Pointer(&kinds[0]), int32(len(kinds)), b.X, b.Y, b.Z, unsafe.Pointer(&msg[0]), int32(len(msg)))
	if p == 0 {
		if strictBuild {
			fmt.Fprintf(os.Stderr, "gpu: kernel %s cannot run on the GPU: Vulkan cannot compile it: %s. To run it on the CPU, build without -gpu=strict and MARMOT_GPU_STRICT\n", info.Name, cString(msg))
			os.Exit(2)
		}
		v.cpu[info] = true
		fmt.Fprintf(os.Stderr, "gpu: kernel %s runs on the CPU: Vulkan cannot compile it: %s\n", info.Name, cString(msg))
		return 0
	}
	v.pipes[key] = p
	return p
}

func (v *vulkanBackend) launch(info *Info, fn any, grid Grid, block Block, args []any, run func(Thread)) <-chan struct{} {
	if info == nil || info.SPIRV == "" {
		return cpuBackend{}.launch(info, fn, grid, block, args, run)
	}
	g, b := dims(grid, block)
	if n := uint64(b.X) * uint64(b.Y) * uint64(b.Z); n > uint64(v.maxBlk) || b.X > v.maxDim[0] || b.Y > v.maxDim[1] || b.Z > v.maxDim[2] {
		panic(fmt.Sprintf("gpu: kernel %s: a block of %dx%dx%d threads; this GPU runs at most %d (%dx%dx%d)", info.Name, b.X, b.Y, b.Z, v.maxBlk, v.maxDim[0], v.maxDim[1], v.maxDim[2]))
	}
	if g.X > v.maxGrid[0] || g.Y > v.maxGrid[1] {
		panic(fmt.Sprintf("gpu: kernel %s: a grid of %dx%d blocks; this GPU runs at most %dx%d", info.Name, g.X, g.Y, v.maxGrid[0], v.maxGrid[1]))
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	pipe := v.pipeline(info, b)
	if pipe == 0 {
		trace(info.Name, "CPU: Vulkan cannot compile it")
		v.mu.Unlock()
		defer v.mu.Lock()
		return cpuBackend{}.launch(info, fn, grid, block, args, run)
	}
	bufs := make([]uintptr, info.bindings())
	defer func() {
		for _, buf := range bufs {
			rt_vk_release_buffer(buf)
		}
	}()
	buffer := func(binding int, data []byte) []byte {
		buf := rt_vk_buffer(uintptr(len(data)))
		if buf == 0 {
			panic(fmt.Sprintf("gpu: kernel %s: no Vulkan buffer of %d bytes", info.Name, len(data)))
		}
		bufs[binding] = buf
		dev := unsafe.Slice((*byte)(rt_vk_contents(buf)), max(len(data), 4))
		copy(dev, data)
		return dev
	}
	type readback struct{ src, dst []byte }
	var reads []readback
	uniform := make([]byte, info.UniformSize)
	for i, p := range info.Params {
		if p.Offset >= 0 {
			binary.LittleEndian.PutUint32(uniform[p.Offset:], word(args[i]))
		}
		if p.Binding < 0 {
			continue
		}
		data, _ := sliceBytes(args[i])
		if p.Len >= 0 {
			binary.LittleEndian.PutUint32(uniform[p.Len:], uint32(len(data)/4))
		}
		dev := buffer(p.Binding, data)
		if p.Written && len(data) > 0 {
			reads = append(reads, readback{dev[:len(data)], data})
		}
	}
	if info.One >= 0 {
		binary.LittleEndian.PutUint32(uniform[info.One:], 0x3f800000)
	}
	if info.Uniform >= 0 {
		buffer(info.Uniform, uniform)
	}
	var errWord []byte
	if info.Err >= 0 {
		errWord = buffer(info.Err, nil)
	}
	msg := make([]byte, 1024)
	if rt_vk_launch(pipe, g.X, g.Y, g.Z, unsafe.Pointer(&bufs[0]), int32(len(bufs)), unsafe.Pointer(&msg[0]), int32(len(msg))) != 0 {
		panic(fmt.Sprintf("gpu: kernel %s: %s", info.Name, cString(msg)))
	}
	trace(info.Name, "GPU")
	for _, r := range reads {
		copy(r.dst, r.src)
	}
	if errWord != nil {
		if k := binary.LittleEndian.Uint32(errWord); k > 0 {
			at := "?"
			if int(k) <= len(info.Pos) {
				at = info.Pos[k-1]
			}
			panic(fmt.Sprintf("gpu: kernel %s: index out of range or division by zero at %s", info.Name, at))
		}
	}
	return closed
}
