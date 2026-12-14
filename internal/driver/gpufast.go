package driver

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// -gpu=fast (or MARMOT_GPU_FAST=1 in a -gpu build): the math functions of
// package gpu (Sin, Cos, Exp, Log, Tanh, Pow) run libdevice's code on the
// GPU. libdevice is the math library of the CUDA toolkit, a bitcode file that
// the backend links into each kernel's PTX module. marmot reads it from the
// toolkit installed on the build machine and never ships a copy. Results
// can differ from the CPU device in the last bits, within libdevice's
// documented error bounds. Without -gpu=fast the kernels run Go's portable
// math code and give the CPU device's bits.

// libdeviceRel is the place of libdevice in a CUDA toolkit.
const libdeviceRel = "nvvm/libdevice/libdevice.10.bc"

// gpuFast reports whether the build asks for libdevice math.
func (b *build) gpuFast() bool {
	return b.cfg.GPU != "" && (b.cfg.GPUFast || os.Getenv("MARMOT_GPU_FAST") == "1")
}

// gpuLibdevice is the libdevice file of a -gpu=fast build, or "" (no
// -gpu=fast, or no toolkit found: then the kernels keep Go's math code).
func (b *build) gpuLibdevice() string { return b.gpuLib }

// checkGPUFast finds libdevice for a -gpu=fast build. Without a toolkit the
// build goes on with Go's math code and says so, and a strict build fails.
func (b *build) checkGPUFast() error {
	if !b.gpuFast() {
		return nil
	}
	b.gpuLib = findLibdevice(cudaRoots())
	if b.gpuLib != "" {
		return nil
	}
	if b.gpuStrict() {
		return fmt.Errorf("gpu: -gpu=fast needs libdevice from the CUDA toolkit, and marmot found none. Set CUDA_PATH to the toolkit directory, or remove fast")
	}
	fmt.Fprintln(b.cfg.Stderr, "gpu: -gpu=fast found no CUDA toolkit, so the kernels use Go's math code. Set CUDA_PATH to the toolkit directory.")
	return nil
}

// cudaRoots are the directories that may hold the CUDA toolkit, in order:
// CUDA_PATH, CUDA_HOME, the parent of the directory of nvcc on PATH, then
// the usual install directories.
func cudaRoots() []string {
	var roots []string
	for _, k := range []string{"CUDA_PATH", "CUDA_HOME"} {
		if v := os.Getenv(k); v != "" {
			roots = append(roots, v)
		}
	}
	if nvcc, err := exec.LookPath("nvcc"); err == nil {
		if real, err := filepath.EvalSymlinks(nvcc); err == nil {
			nvcc = real
		}
		roots = append(roots, filepath.Dir(filepath.Dir(nvcc)))
	}
	return append(roots, "/usr/local/cuda", "/opt/cuda")
}

// findLibdevice is the libdevice file of the first root that has one, or "".
func findLibdevice(roots []string) string {
	for _, r := range roots {
		p := filepath.Join(r, libdeviceRel)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			if abs, err := filepath.Abs(p); err == nil {
				return abs
			}
			return p
		}
	}
	return ""
}
