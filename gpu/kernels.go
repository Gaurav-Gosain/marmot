package gpu

// Kernel types, one for each number of parameters after the Thread. The
// lowering of a kernel func makes one with NewKernelN; its Launch method
// takes the same argument types as the kernel, so the compiler checks them.
// Written by hand from the same pattern; keep them alike.

// Kernel0 is a kernel with 0 parameters after its Thread.
type Kernel0 struct {
	fn   func(Thread)
	info *Info
}

// NewKernel0 returns the kernel fn, which runs on the GPU as info says.
func NewKernel0(fn func(Thread), info *Info) *Kernel0 {
	return &Kernel0{fn, info}
}

// Launch runs the kernel on the default device. The returned channel is
// closed when the kernel has run and the slices it writes hold the results.
func (k *Kernel0) Launch(grid Grid, block Block) <-chan struct{} {
	return Default().launch(k.info, k.fn, grid, block, []any{}, func(t Thread) { k.fn(t) })
}

// LaunchOn runs the kernel on device dev, as Launch does on the default
// device.
func (k *Kernel0) LaunchOn(dev *Device, grid Grid, block Block) <-chan struct{} {
	return dev.launch(k.info, k.fn, grid, block, []any{}, func(t Thread) { k.fn(t) })
}

// Kernel1 is a kernel with 1 parameter after its Thread.
type Kernel1[A any] struct {
	fn   func(Thread, A)
	info *Info
}

// NewKernel1 returns the kernel fn, which runs on the GPU as info says.
func NewKernel1[A any](fn func(Thread, A), info *Info) *Kernel1[A] {
	return &Kernel1[A]{fn, info}
}

// Launch runs the kernel on the default device. The returned channel is
// closed when the kernel has run and the slices it writes hold the results.
func (k *Kernel1[A]) Launch(grid Grid, block Block, a A) <-chan struct{} {
	return Default().launch(k.info, k.fn, grid, block, []any{a}, func(t Thread) { k.fn(t, a) })
}

// LaunchOn runs the kernel on device dev, as Launch does on the default
// device.
func (k *Kernel1[A]) LaunchOn(dev *Device, grid Grid, block Block, a A) <-chan struct{} {
	return dev.launch(k.info, k.fn, grid, block, []any{a}, func(t Thread) { k.fn(t, a) })
}

// Kernel2 is a kernel with 2 parameters after its Thread.
type Kernel2[A, B any] struct {
	fn   func(Thread, A, B)
	info *Info
}

// NewKernel2 returns the kernel fn, which runs on the GPU as info says.
func NewKernel2[A, B any](fn func(Thread, A, B), info *Info) *Kernel2[A, B] {
	return &Kernel2[A, B]{fn, info}
}

// Launch runs the kernel on the default device. The returned channel is
// closed when the kernel has run and the slices it writes hold the results.
func (k *Kernel2[A, B]) Launch(grid Grid, block Block, a A, b B) <-chan struct{} {
	return Default().launch(k.info, k.fn, grid, block, []any{a, b}, func(t Thread) { k.fn(t, a, b) })
}

// LaunchOn runs the kernel on device dev, as Launch does on the default
// device.
func (k *Kernel2[A, B]) LaunchOn(dev *Device, grid Grid, block Block, a A, b B) <-chan struct{} {
	return dev.launch(k.info, k.fn, grid, block, []any{a, b}, func(t Thread) { k.fn(t, a, b) })
}

// Kernel3 is a kernel with 3 parameters after its Thread.
type Kernel3[A, B, C any] struct {
	fn   func(Thread, A, B, C)
	info *Info
}

// NewKernel3 returns the kernel fn, which runs on the GPU as info says.
func NewKernel3[A, B, C any](fn func(Thread, A, B, C), info *Info) *Kernel3[A, B, C] {
	return &Kernel3[A, B, C]{fn, info}
}

// Launch runs the kernel on the default device. The returned channel is
// closed when the kernel has run and the slices it writes hold the results.
func (k *Kernel3[A, B, C]) Launch(grid Grid, block Block, a A, b B, c C) <-chan struct{} {
	return Default().launch(k.info, k.fn, grid, block, []any{a, b, c}, func(t Thread) { k.fn(t, a, b, c) })
}

// LaunchOn runs the kernel on device dev, as Launch does on the default
// device.
func (k *Kernel3[A, B, C]) LaunchOn(dev *Device, grid Grid, block Block, a A, b B, c C) <-chan struct{} {
	return dev.launch(k.info, k.fn, grid, block, []any{a, b, c}, func(t Thread) { k.fn(t, a, b, c) })
}

// Kernel4 is a kernel with 4 parameters after its Thread.
type Kernel4[A, B, C, D any] struct {
	fn   func(Thread, A, B, C, D)
	info *Info
}

// NewKernel4 returns the kernel fn, which runs on the GPU as info says.
func NewKernel4[A, B, C, D any](fn func(Thread, A, B, C, D), info *Info) *Kernel4[A, B, C, D] {
	return &Kernel4[A, B, C, D]{fn, info}
}

// Launch runs the kernel on the default device. The returned channel is
// closed when the kernel has run and the slices it writes hold the results.
func (k *Kernel4[A, B, C, D]) Launch(grid Grid, block Block, a A, b B, c C, d D) <-chan struct{} {
	return Default().launch(k.info, k.fn, grid, block, []any{a, b, c, d}, func(t Thread) { k.fn(t, a, b, c, d) })
}

// LaunchOn runs the kernel on device dev, as Launch does on the default
// device.
func (k *Kernel4[A, B, C, D]) LaunchOn(dev *Device, grid Grid, block Block, a A, b B, c C, d D) <-chan struct{} {
	return dev.launch(k.info, k.fn, grid, block, []any{a, b, c, d}, func(t Thread) { k.fn(t, a, b, c, d) })
}

// Kernel5 is a kernel with 5 parameters after its Thread.
type Kernel5[A, B, C, D, E any] struct {
	fn   func(Thread, A, B, C, D, E)
	info *Info
}

// NewKernel5 returns the kernel fn, which runs on the GPU as info says.
func NewKernel5[A, B, C, D, E any](fn func(Thread, A, B, C, D, E), info *Info) *Kernel5[A, B, C, D, E] {
	return &Kernel5[A, B, C, D, E]{fn, info}
}

// Launch runs the kernel on the default device. The returned channel is
// closed when the kernel has run and the slices it writes hold the results.
func (k *Kernel5[A, B, C, D, E]) Launch(grid Grid, block Block, a A, b B, c C, d D, e E) <-chan struct{} {
	return Default().launch(k.info, k.fn, grid, block, []any{a, b, c, d, e}, func(t Thread) { k.fn(t, a, b, c, d, e) })
}

// LaunchOn runs the kernel on device dev, as Launch does on the default
// device.
func (k *Kernel5[A, B, C, D, E]) LaunchOn(dev *Device, grid Grid, block Block, a A, b B, c C, d D, e E) <-chan struct{} {
	return dev.launch(k.info, k.fn, grid, block, []any{a, b, c, d, e}, func(t Thread) { k.fn(t, a, b, c, d, e) })
}

// Kernel6 is a kernel with 6 parameters after its Thread.
type Kernel6[A, B, C, D, E, F any] struct {
	fn   func(Thread, A, B, C, D, E, F)
	info *Info
}

// NewKernel6 returns the kernel fn, which runs on the GPU as info says.
func NewKernel6[A, B, C, D, E, F any](fn func(Thread, A, B, C, D, E, F), info *Info) *Kernel6[A, B, C, D, E, F] {
	return &Kernel6[A, B, C, D, E, F]{fn, info}
}

// Launch runs the kernel on the default device. The returned channel is
// closed when the kernel has run and the slices it writes hold the results.
func (k *Kernel6[A, B, C, D, E, F]) Launch(grid Grid, block Block, a A, b B, c C, d D, e E, f F) <-chan struct{} {
	return Default().launch(k.info, k.fn, grid, block, []any{a, b, c, d, e, f}, func(t Thread) { k.fn(t, a, b, c, d, e, f) })
}

// LaunchOn runs the kernel on device dev, as Launch does on the default
// device.
func (k *Kernel6[A, B, C, D, E, F]) LaunchOn(dev *Device, grid Grid, block Block, a A, b B, c C, d D, e E, f F) <-chan struct{} {
	return dev.launch(k.info, k.fn, grid, block, []any{a, b, c, d, e, f}, func(t Thread) { k.fn(t, a, b, c, d, e, f) })
}

// Kernel7 is a kernel with 7 parameters after its Thread.
type Kernel7[A, B, C, D, E, F, G any] struct {
	fn   func(Thread, A, B, C, D, E, F, G)
	info *Info
}

// NewKernel7 returns the kernel fn, which runs on the GPU as info says.
func NewKernel7[A, B, C, D, E, F, G any](fn func(Thread, A, B, C, D, E, F, G), info *Info) *Kernel7[A, B, C, D, E, F, G] {
	return &Kernel7[A, B, C, D, E, F, G]{fn, info}
}

// Launch runs the kernel on the default device. The returned channel is
// closed when the kernel has run and the slices it writes hold the results.
func (k *Kernel7[A, B, C, D, E, F, G]) Launch(grid Grid, block Block, a A, b B, c C, d D, e E, f F, g G) <-chan struct{} {
	return Default().launch(k.info, k.fn, grid, block, []any{a, b, c, d, e, f, g}, func(t Thread) { k.fn(t, a, b, c, d, e, f, g) })
}

// LaunchOn runs the kernel on device dev, as Launch does on the default
// device.
func (k *Kernel7[A, B, C, D, E, F, G]) LaunchOn(dev *Device, grid Grid, block Block, a A, b B, c C, d D, e E, f F, g G) <-chan struct{} {
	return dev.launch(k.info, k.fn, grid, block, []any{a, b, c, d, e, f, g}, func(t Thread) { k.fn(t, a, b, c, d, e, f, g) })
}

// Kernel8 is a kernel with 8 parameters after its Thread.
type Kernel8[A, B, C, D, E, F, G, H any] struct {
	fn   func(Thread, A, B, C, D, E, F, G, H)
	info *Info
}

// NewKernel8 returns the kernel fn, which runs on the GPU as info says.
func NewKernel8[A, B, C, D, E, F, G, H any](fn func(Thread, A, B, C, D, E, F, G, H), info *Info) *Kernel8[A, B, C, D, E, F, G, H] {
	return &Kernel8[A, B, C, D, E, F, G, H]{fn, info}
}

// Launch runs the kernel on the default device. The returned channel is
// closed when the kernel has run and the slices it writes hold the results.
func (k *Kernel8[A, B, C, D, E, F, G, H]) Launch(grid Grid, block Block, a A, b B, c C, d D, e E, f F, g G, h H) <-chan struct{} {
	return Default().launch(k.info, k.fn, grid, block, []any{a, b, c, d, e, f, g, h}, func(t Thread) { k.fn(t, a, b, c, d, e, f, g, h) })
}

// LaunchOn runs the kernel on device dev, as Launch does on the default
// device.
func (k *Kernel8[A, B, C, D, E, F, G, H]) LaunchOn(dev *Device, grid Grid, block Block, a A, b B, c C, d D, e E, f F, g G, h H) <-chan struct{} {
	return dev.launch(k.info, k.fn, grid, block, []any{a, b, c, d, e, f, g, h}, func(t Thread) { k.fn(t, a, b, c, d, e, f, g, h) })
}
