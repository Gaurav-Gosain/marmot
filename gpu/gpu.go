// Package gpu runs kernels: functions that run once for each thread of a
// grid of blocks, as on a GPU.
//
// In a .mgo file a kernel is a function declared with kernel func. Its first
// parameter is a Thread; the others are slices of int32, uint32 or float32
// (GPU buffers) and values of those types and bool:
//
//	kernel func saxpy(t gpu.Thread, a float32, x, y []float32) {
//		i := t.Global.X
//		if i < uint32(len(y)) {
//			y[i] = a*x[i] + y[i]
//		}
//	}
//
//	<-gpu.Launch(saxpy, gpu.Grid{X: (n + 255) / 256}, gpu.Block{X: 256}, a, x, y)
//
// marmot gen checks that the kernel uses only what WGSL, the shader language
// of WebGPU, has, and writes its WGSL into the lowering. A program that marmot
// builds with -target web runs the kernel on the browser's GPU through
// WebGPU. Every other build runs it on the CPU device: the threads of a block
// in order, the blocks in parallel.
//
// Launch copies the slices to the GPU, runs the kernel, and copies the
// slices the kernel writes back into the same slices. Wait for the channel
// that Launch returns before the program reads them. Launches run in the
// order of the calls. LaunchOn runs a kernel on a given device, such as
// CPU() to check a GPU result.
//
// A kernel can declare arrays that the threads of a block share, and wait
// for the other threads of its block with Barrier:
//
//	shared var tile [256]float32
//	tile[t.Local.X] = x[t.Global.X]
//	t.Barrier()
//
// On the GPU a shared variable is a WGSL var<workgroup>. Every thread of the
// block must reach each Barrier: marmot gen rejects a Barrier after a
// condition that depends on the thread (M0422). On the CPU device each
// thread of such a kernel runs on a goroutine of its own.
//
// # Running on a GPU
//
// Build the program with marmot build -target web and open it in a browser
// that has WebGPU. When the browser has no GPU adapter, the kernels run on
// the CPU device.
//
// Build the program with marmot build -gpu to run the kernels on an NVIDIA
// GPU through CUDA. marmot compiles each kernel func to PTX for the
// architecture that -gpu names (sm_75 by default). When the program finds no
// CUDA driver or no GPU, or when MARMOT_GPU=0 is set, the kernels run on the
// CPU device. An index out of range or a division by zero in a kernel stops
// the kernel, and Launch panics with the position in the .mgo file.
//
// A kernel that marmot cannot compile for the GPU runs on the CPU device.
// The build prints a line that names the kernel and the reason, for
// example:
//
//	gpu: kernel scale (main.mgo:12) runs on the CPU: it calls main.helper
//
// Build with -gpu=strict (or -gpu=sm_86,strict), or set MARMOT_GPU_STRICT=1,
// to make this line a build error. Set MARMOT_GPUTRACE=1 to see where each
// kernel runs.
//
// A build for any other target runs the kernels on the CPU device, so the
// same program and its tests run on the host. To check a GPU result, run
// the kernel again with LaunchOn(CPU(), ...) and compare.
//
// Launch also runs a plain Go function of the shape of a kernel, without
// kernel func. It always runs on the CPU device.
//
// # Races
//
// In a program built with -race, the CPU device runs each thread of a
// kernel on a goroutine of its own. The race detector then reports two
// threads that use the same memory without a Barrier between them. Emulator
// returns a device that runs the threads this way in every build.
//
// # Differences from Go
//
// gc cannot read a .mgo file. It builds the Go that marmot gen writes: a
// kernel func becomes a plain Go function and a Kernel value that holds its
// WGSL. With gc the kernels run on the CPU device, so a program gives the
// same results as with marmot. A shared var becomes a call to Shared and
// t.Barrier() a call to Thread.Barrier.
package gpu

import (
	"fmt"
	"reflect"
	"sync"

	"github.com/Gaurav-Gosain/marmot/mgo"
)

// Dim is a size or a position in up to three dimensions.
type Dim struct{ X, Y, Z uint32 }

// Grid is the number of blocks of a launch in each dimension. A zero
// dimension counts as 1.
type Grid Dim

// Block is the number of threads of each block. A zero dimension counts as
// 1. WebGPU allows at most 256 threads in a block (1024 on many devices).
type Block Dim

// Thread is the position of one thread in the grid.
type Thread struct {
	Global    Dim // the position in the whole grid: Group*GroupSize + Local
	Local     Dim // the position in the block
	Group     Dim // the position of the block in the grid
	GroupSize Dim // the size of a block
	Grid      Dim // the number of blocks
	bar       *barrier
}

// Barrier waits until every thread of the block has reached it. Every
// thread of the block must call it the same number of times.
func (t Thread) Barrier() {
	if t.bar != nil {
		t.bar.wait()
	}
}

// Shared returns the block's shared variable number k of type T: every
// thread of the block gets the same one. The lowering of shared var
// declares a kernel's shared variables with it. On the GPU they are WGSL
// var<workgroup> variables.
func Shared[T any](t Thread, k int) *T {
	if t.bar == nil {
		return new(T) // the threads of the block run in order, without Barrier
	}
	return t.bar.slot(k, func() any { return new(T) }).(*T)
}

// Info is what marmot gen writes for a kernel: the WGSL and how the
// parameters bind to it.
type Info struct {
	Name string // the kernel's name
	WGSL string // the compute shader; "" when the kernel has none
	// MSL is the kernel in the Metal Shading Language, with the bindings of
	// WGSL; marmot gen writes it only when Metal is true.
	MSL string
	// SPIRV is the kernel as a SPIR-V module (little-endian words), with
	// the bindings of WGSL; marmot gen writes it only when Vulkan is true.
	SPIRV  string
	Params []Param // one for each parameter after the Thread
	// Uniform is the binding of the uniform buffer that holds the
	// parameters that are not slices, or -1. UniformSize is its size.
	Uniform, UniformSize int
	// Err is the binding of the error word, or -1. A nonzero word is
	// 1 + the index in Pos of the check that failed.
	Err int
	// One is the offset in the uniform buffer of the float32 1 that the
	// WGSL of a float32 multiply uses, or -1.
	One int
	Pos []string // the source positions of the checks
	// Shared reports whether the kernel has shared variables or calls
	// Barrier: the CPU device then runs each thread of a block on a
	// goroutine of its own.
	Shared bool
}

// Param is how one kernel parameter binds.
type Param struct {
	Binding int  // the storage binding of a slice, or -1
	Written bool // the kernel writes the slice
	Offset  int  // the offset in the uniform buffer of a value, or -1
	Len     int  // the offset in the uniform buffer of a slice's length, or -1
}

// A Device runs kernels.
type Device struct {
	name string
	mu   sync.Mutex
	last <-chan struct{} // closed when the last launch is done
	be   backend
}

// backend is the implementation of a device.
type backend interface {
	// fn is the kernel's function (the CUDA device finds its PTX by it),
	// or nil.
	launch(info *Info, fn any, grid Grid, block Block, args []any, run func(Thread)) <-chan struct{}
}

// Name names the device: "cpu", "cpu-threads" (Emulator), "cuda",
// "webgpu" or "metal".
func (d *Device) Name() string { return d.name }

var (
	cpuDevice = &Device{name: "cpu", be: cpuBackend{}}
	emuDevice = &Device{name: "cpu-threads", be: cpuBackend{threads: true}}
)

// CPU returns the CPU device. In a program built with -race it runs as
// Emulator does, so the race detector checks every kernel.
func CPU() *Device { return cpuDevice }

// Emulator returns the CPU device that runs every thread of a launch on a
// goroutine of its own, as a GPU runs them at the same time. Built with
// -race, a program then reports two threads that touch the same memory
// without a Barrier between them, in one block or in two. It is slower
// than CPU, which runs the threads of a block in order.
func Emulator() *Device { return emuDevice }

var (
	defaultOnce sync.Once
	defaultDev  *Device
)

// Default returns the device that launches use: WebGPU in a browser when
// it has an adapter, else the CPU.
func Default() *Device {
	defaultOnce.Do(func() {
		defaultDev = platformDevice()
		if defaultDev == nil {
			defaultDev = cpuDevice
		}
	})
	return defaultDev
}

func (d *Device) launch(info *Info, fn any, grid Grid, block Block, args []any, run func(Thread)) <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.last != nil {
		<-d.last // a launch reads what the one before it wrote
	}
	checkLimits(grid, block)
	done := d.be.launch(info, fn, grid, block, args, run)
	d.last = done
	return done
}

// The limits of a launch: WebGPU's default limits, which every device
// keeps, so that a program that runs on the CPU runs on the GPU too.
const (
	MaxGroups       = 65535 // blocks in each dimension of the grid
	MaxBlockThreads = 256   // threads in a block
	MaxBlockXY      = 256   // threads in dimension X or Y of a block
	MaxBlockZ       = 64    // threads in dimension Z of a block
)

func checkLimits(grid Grid, block Block) {
	g, b := dims(grid, block)
	switch {
	case g.X > MaxGroups || g.Y > MaxGroups || g.Z > MaxGroups:
		panic(fmt.Sprintf("gpu: the grid %dx%dx%d has more than %d blocks in a dimension", g.X, g.Y, g.Z, MaxGroups))
	case b.X > MaxBlockXY || b.Y > MaxBlockXY || b.Z > MaxBlockZ || uint64(b.X)*uint64(b.Y)*uint64(b.Z) > MaxBlockThreads:
		panic(fmt.Sprintf("gpu: the block %dx%dx%d has more than %d threads, or more than %d in X or Y, or %d in Z", b.X, b.Y, b.Z, MaxBlockThreads, MaxBlockXY, MaxBlockZ))
	}
}

func dims(g Grid, b Block) (Dim, Dim) {
	one := func(v uint32) uint32 { return max(v, 1) }
	return Dim{one(g.X), one(g.Y), one(g.Z)}, Dim{one(b.X), one(b.Y), one(b.Z)}
}

// cpuBackend runs a kernel on the CPU: the blocks in parallel, the threads
// of a block in order, or with Info.Shared each thread on a goroutine with
// a barrier between them. With threads set, or in a -race build, it
// emulates the GPU instead (emulate).
type cpuBackend struct {
	threads bool
}

func (c cpuBackend) launch(info *Info, _ any, grid Grid, block Block, args []any, run func(Thread)) <-chan struct{} {
	g, b := dims(grid, block)
	groups := int(g.X) * int(g.Y) * int(g.Z)
	threads := int(b.X) * int(b.Y) * int(b.Z)
	if c.threads || raceEnabled {
		emulate(g, b, groups, threads, run)
		return closed
	}
	mgo.ParallelFor(groups, func(lo, hi int) {
		for k := lo; k < hi; k++ {
			if info == nil || !info.Shared {
				for j := range threads {
					run(threadAt(g, b, k, j, nil))
				}
				continue
			}
			runBlock(threads, func(j int, bar *barrier) { run(threadAt(g, b, k, j, bar)) })
		}
	})
	return closed
}

// threadAt is thread j of block k of a launch over grid g with blocks b.
func threadAt(g, b Dim, k, j int, bar *barrier) Thread {
	grp := Dim{uint32(k % int(g.X)), uint32(k / int(g.X) % int(g.Y)), uint32(k / (int(g.X) * int(g.Y)))}
	l := Dim{uint32(j % int(b.X)), uint32(j / int(b.X) % int(b.Y)), uint32(j / (int(b.X) * int(b.Y)))}
	return Thread{
		Global:    Dim{grp.X*b.X + l.X, grp.Y*b.Y + l.Y, grp.Z*b.Z + l.Z},
		Local:     l,
		Group:     grp,
		GroupSize: b,
		Grid:      g,
		bar:       bar,
	}
}

// emuThreads is the most threads that emulate runs at the same time. The
// race detector allows 8128 goroutines alive at once (more ends the program
// in gc and stalls it in marmot), so a wave leaves room for the program's
// own goroutines.
const emuThreads = 1 << 12

// emulate runs every thread of a launch on a goroutine of its own, with a
// barrier for each block, so that the race detector sees two threads that
// touch the same memory without a Barrier between them, in one block or
// in two. The blocks run in waves of at most emuThreads threads: the
// threads of one wave run at the same time, and a wave starts when the
// one before it has ended, so a race between threads of two waves is not
// seen. When threads panic, emulate panics with the first value after
// its wave has ended.
func emulate(g, b Dim, groups, threads int, run func(Thread)) {
	per := max(1, emuThreads/threads)
	for lo := 0; lo < groups; lo += per {
		hi := min(groups, lo+per)
		var (
			wg       sync.WaitGroup
			mu       sync.Mutex
			panicked bool
			value    any
		)
		wg.Add(hi - lo)
		for k := lo; k < hi; k++ {
			go func() {
				defer wg.Done()
				defer func() {
					if r := recover(); r != nil {
						mu.Lock()
						if !panicked {
							panicked, value = true, r
						}
						mu.Unlock()
					}
				}()
				runBlock(threads, func(j int, bar *barrier) { run(threadAt(g, b, k, j, bar)) })
			}()
		}
		wg.Wait()
		if panicked {
			panic(value)
		}
	}
}

var closed = func() chan struct{} { c := make(chan struct{}); close(c); return c }()

// Launch runs the kernel k over grid with block threads in each block, with
// args after its Thread parameter. In a .mgo file the lowering turns a
// Launch of a kernel func into the typed Launch method of its Kernel, which
// runs on the GPU. This form runs any function of the right shape on the
// CPU device, through reflection.
func Launch(k any, grid Grid, block Block, args ...any) <-chan struct{} {
	return LaunchOn(cpuDevice, k, grid, block, args...)
}

// LaunchOn runs the kernel k on device dev, as Launch does on the default
// device. In a .mgo file it runs the kernel's shader where dev runs WGSL.
// Elsewhere it runs on the CPU device whatever dev is.
func LaunchOn(dev *Device, k any, grid Grid, block Block, args ...any) <-chan struct{} {
	fv := reflect.ValueOf(k)
	if fv.Kind() != reflect.Func || fv.Type().NumIn() != len(args)+1 || fv.Type().In(0) != reflect.TypeFor[Thread]() {
		panic(fmt.Sprintf("gpu.Launch: %T is not a kernel with %d parameters after its Thread", k, len(args)))
	}
	in := make([]reflect.Value, len(args)+1)
	for i, a := range args {
		in[i+1] = reflect.ValueOf(a)
	}
	return cpuDevice.launch(&Info{Name: "kernel", Shared: true}, nil, grid, block, args, func(t Thread) {
		call := make([]reflect.Value, len(in))
		copy(call, in)
		call[0] = reflect.ValueOf(t)
		fv.Call(call)
	})
}
