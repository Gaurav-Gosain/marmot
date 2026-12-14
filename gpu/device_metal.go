//go:build marmot && darwin && marmot_metal

package gpu

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"sync"
	"unsafe"
)

// The Metal device of the runtime (runtime/core/gpu/metal.c). Handles are
// Objective-C objects, passed as uintptr.

//go:linkname rt_metal_available rt_metal_available
func rt_metal_available() int32

//go:linkname rt_metal_pipeline rt_metal_pipeline
func rt_metal_pipeline(src unsafe.Pointer, err unsafe.Pointer, errlen int32) uintptr

//go:linkname rt_metal_max_threads rt_metal_max_threads
func rt_metal_max_threads(pipe uintptr) int64

//go:linkname rt_metal_buffer rt_metal_buffer
func rt_metal_buffer(bytes uintptr) uintptr

//go:linkname rt_metal_contents rt_metal_contents
func rt_metal_contents(buf uintptr) unsafe.Pointer

//go:linkname rt_metal_release rt_metal_release
func rt_metal_release(obj uintptr)

//go:linkname rt_metal_launch rt_metal_launch
func rt_metal_launch(pipe uintptr, gx, gy, gz, bx, by, bz uint32, bufs unsafe.Pointer, nbufs int32, err unsafe.Pointer, errlen int32) int32

// platformDevice is the Mac's GPU through Metal, or nil when there is none
// or MARMOT_GPU=0.
func platformDevice() *Device {
	// A -race build runs kernels on the CPU device, so the race detector
	// checks every thread (race.go), as on CUDA.
	if raceEnabled || rt_metal_available() == 0 {
		return nil
	}
	return &Device{name: "metal", be: &metalBackend{pipes: map[*Info]uintptr{}, cpu: map[*Info]bool{}}}
}

// metalBackend runs kernels as Metal compute pipelines, compiled from the
// kernel's MSL on first use. A kernel whose MSL Metal cannot compile runs
// on the CPU device, with one "gpu: kernel ... runs on the CPU" line, as a
// kernel that cannot compile to PTX does in a -gpu build.
type metalBackend struct {
	mu    sync.Mutex
	pipes map[*Info]uintptr
	cpu   map[*Info]bool // kernels Metal cannot compile
}

// cString is the NUL-terminated string at the start of b.
func cString(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

// pipeline is the compute pipeline of the kernel, or 0 when Metal cannot
// compile its MSL (reported once).
func (m *metalBackend) pipeline(info *Info) uintptr {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.pipes[info]; p != 0 || m.cpu[info] {
		return p
	}
	src := append([]byte(info.MSL), 0)
	if os.Getenv("MARMOT_GPU_FAULT") == "badmsl" { // tests: Metal rejects the MSL
		src = append([]byte("#error MARMOT_GPU_FAULT=badmsl\n"), src...)
	}
	msg := make([]byte, 1024)
	p := rt_metal_pipeline(unsafe.Pointer(&src[0]), unsafe.Pointer(&msg[0]), int32(len(msg)))
	if p == 0 {
		if strictBuild {
			fmt.Fprintf(os.Stderr, "gpu: kernel %s cannot run on the GPU: Metal cannot compile it: %s. To run it on the CPU, build without -gpu=strict and MARMOT_GPU_STRICT\n", info.Name, cString(msg))
			os.Exit(2)
		}
		m.cpu[info] = true
		fmt.Fprintf(os.Stderr, "gpu: kernel %s runs on the CPU: Metal cannot compile it: %s\n", info.Name, cString(msg))
		return 0
	}
	m.pipes[info] = p
	return p
}

func (m *metalBackend) launch(info *Info, fn any, grid Grid, block Block, args []any, run func(Thread)) <-chan struct{} {
	if info == nil || info.MSL == "" {
		return cpuBackend{}.launch(info, fn, grid, block, args, run)
	}
	g, b := dims(grid, block)
	pipe := m.pipeline(info)
	if pipe == 0 {
		return cpuBackend{}.launch(info, fn, grid, block, args, run)
	}
	if n := int64(b.X) * int64(b.Y) * int64(b.Z); n > rt_metal_max_threads(pipe) {
		panic(fmt.Sprintf("gpu: kernel %s: a block of %d threads; this GPU runs at most %d", info.Name, n, rt_metal_max_threads(pipe)))
	}
	nbind := max(info.Uniform, info.Err) + 1
	for _, p := range info.Params {
		nbind = max(nbind, p.Binding+1)
	}
	bufs := make([]uintptr, nbind)
	defer func() {
		for _, buf := range bufs {
			rt_metal_release(buf)
		}
	}()
	buffer := func(binding int, data []byte) []byte {
		buf := rt_metal_buffer(uintptr(len(data)))
		if buf == 0 {
			panic(fmt.Sprintf("gpu: kernel %s: no Metal buffer of %d bytes", info.Name, len(data)))
		}
		bufs[binding] = buf
		dev := unsafe.Slice((*byte)(rt_metal_contents(buf)), max(len(data), 4))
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
	if info.Uniform >= 0 {
		buffer(info.Uniform, uniform)
	}
	var errWord []byte
	if info.Err >= 0 {
		errWord = buffer(info.Err, nil)
	}
	msg := make([]byte, 1024)
	if rt_metal_launch(pipe, g.X, g.Y, g.Z, b.X, b.Y, b.Z, unsafe.Pointer(&bufs[0]), int32(len(bufs)), unsafe.Pointer(&msg[0]), int32(len(msg))) != 0 {
		panic(fmt.Sprintf("gpu: kernel %s: %s", info.Name, cString(msg)))
	}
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
