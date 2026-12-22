package driver

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"slices"

	"golang.org/x/tools/go/ast/astutil"
	"golang.org/x/tools/go/packages"
)

// -race builds the program with the race detector (design note:
// rtcore-design-race.md). Instrumentation: codegen marks the functions of
// the packages gc instruments with sanitize_thread, and the backend runs
// LLVM's ThreadSanitizer pass on them (-race). Runtime: build/lib/race holds
// librtcore.a and rtcore.bc built with RT_RACE=1 and the Go flavor of the TSan
// runtime (race_GOOS_GOARCH.o, from compiler-rt/lib/tsan/go, with the four
// names it shares with the C interface renamed to __gotsan_*). The executable
// is position dependent: TSan's Go mapping wants the program's data low and
// the heap at 0xc000000000. A build without -race is unchanged.

// checkRace rejects -race where the runtime cannot support it yet.
func (b *build) checkRace() error {
	if !b.cfg.Race {
		return nil
	}
	if b.goos != "linux" || b.goarch != "amd64" || b.cfg.Static || b.cross() {
		return fmt.Errorf("-race: only native linux/amd64 builds for now (not %s/%s%s)", b.goos, b.goarch, map[bool]string{true: ", -static"}[b.cfg.Static])
	}
	if obj := b.raceObject(); !fileExists(obj) {
		return fmt.Errorf("-race: %s is missing; run make -C runtime/core race", obj)
	}
	return nil
}

// raceObject is the TSan runtime object of the target.
func (b *build) raceObject() string {
	return b.rtLib(fmt.Sprintf("race_%s_%s.o", b.goos, b.goarch))
}

// raceLinkArgs follow the runtime library on the link line.
func (b *build) raceLinkArgs() []string {
	if !b.cfg.Race {
		return nil
	}
	return []string{b.raceObject()}
}

// loaderTags are the build tags: -tags, race under -race (internal/race
// and the standard library's race annotations), and marmot_tracev2 under
// MARMOT_TRACE_V2=1 (tracev2.go).
func (b *build) loaderTags() []string {
	tags := b.cfg.Tags
	if b.cfg.Race && !slices.Contains(tags, "race") {
		tags = append(slices.Clip(tags), "race")
	}
	// -gpu: package gpu has the CUDA device (gpu/device_cuda.go).
	if b.cfg.GPU != "" && !slices.Contains(tags, "marmot_gpu") {
		tags = append(slices.Clip(tags), "marmot_gpu")
	}
	// Build info (on unless MARMOT_BUILDINFO=0): package runtime reads the linked build info
	// (modinfo_on.go); without it the runtime is as before (buildinfo.go).
	if buildInfoOn() {
		tags = append(slices.Clip(tags), "marmot_buildinfo")
	}
	// -target workers: net/http's Transport uses the Worker's fetch
	// (lib/src/net/http/roundtrip_marmot_workers.go).
	if b.cfg.BuildMode == "workers" {
		tags = append(slices.Clip(tags), "marmot_workers")
	}
	// MARMOT_WASM_SMALL=1: the small runtime output of wasmSmall (wasm.go).
	if wasmSmall(b.goarch) {
		tags = append(slices.Clip(tags), "marmot_small")
	}
	// -target web: packages web and web/wgpu use the page's host imports
	// (web.go).
	if b.cfg.BuildMode == "web" {
		tags = append(slices.Clip(tags), "marmot_web")
	}
	// -target js/wasm: lib/src files only for the js target (jstarget.go).
	if b.cfg.BuildMode == jsBuildMode {
		tags = append(slices.Clip(tags), "marmot_js")
	}
	// -gpu=strict: package gpu stops the program when Metal cannot compile
	// a kernel (gpu/strict_on.go).
	if b.gpuStrict() {
		tags = append(slices.Clip(tags), "marmot_gpu_strict")
	}
	// MARMOT_GPU_EXACT=1: Sin and Cos of package gpu give the CPU device's
	// bits on Metal, Vulkan and WebGPU (gpu/exact_on.go): marmot gen writes
	// them with package kmath's integer code.
	if os.Getenv("MARMOT_GPU_EXACT") == "1" {
		tags = append(slices.Clip(tags), "marmot_gpu_exact")
	}
	// darwin: package gpu runs kernels with Metal (gpu/device_metal.go), and
	// marmot gen writes their MSL. MARMOT_GPU_METAL=0 keeps them on the CPU
	// device. Only package gpu has files under this tag.
	if b.srcGOOS() == "darwin" && os.Getenv("MARMOT_GPU_METAL") != "0" {
		tags = append(slices.Clip(tags), "marmot_metal")
	}
	// MARMOT_GPU_VULKAN=1 on linux: package gpu runs kernels with Vulkan
	// (gpu/device_vulkan.go), and marmot gen writes their SPIR-V. With -gpu
	// the CUDA device stays (device_vulkan.go needs !marmot_gpu), but the
	// tag still selects the SPIR-V. Only package gpu has files under it.
	if b.srcGOOS() == "linux" && os.Getenv("MARMOT_GPU_VULKAN") == "1" {
		tags = append(slices.Clip(tags), "marmot_vulkan")
	}
	return b.mapdirTags(b.msampleTags(b.traceV2Tags(tags)))
}

// hostPackages reports whether the program may import marmot's host
// packages: package web and its bindings under -target web, package workers
// under -target workers, and a wasip1 program whose first load found an
// import of one missing (hostImported: web/fetch, for the terminal of the
// play page). A module that does not require marmot then gets them from the
// root (loader.Config.HostPackages).
func (b *build) hostPackages() bool {
	return b.cfg.BuildMode == "web" || b.cfg.BuildMode == "workers" || b.hostImported
}

// dropRaceOff removes, in package runtime, every statement
// if raceenabled { ... } and if raceenabled && x { ... } (no init, no else)
// while raceenabled is the false constant of race_off.go: a build without
// -race then compiles the same code as before the race annotations existed.
// Without this, dev builds keep the dead blocks with their calls to the empty
// hooks, and the larger functions change inlining at -O2. Only the
// statements' lines remain different (the pc table). It runs before SSA, on
// the type-checked syntax; nothing else is changed.
func dropRaceOff(pkgs []*packages.Package) {
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if p.PkgPath != "runtime" || p.TypesInfo == nil {
			return
		}
		for _, f := range p.Syntax {
			astutil.Apply(f, func(c *astutil.Cursor) bool {
				if s, ok := c.Node().(*ast.IfStmt); ok && c.Index() >= 0 && s.Init == nil && s.Else == nil && raceOffCond(p.TypesInfo, s.Cond) {
					c.Delete()
					return false
				}
				return true
			}, nil)
		}
	})
}

// raceOffCond reports whether e is raceenabled, or a && chain whose first
// operand is raceenabled, with raceenabled the runtime's false constant.
func raceOffCond(info *types.Info, e ast.Expr) bool {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
			continue
		case *ast.BinaryExpr:
			if x.Op != token.LAND {
				return false
			}
			e = x.X
			continue
		case *ast.Ident:
			c, ok := info.Uses[x].(*types.Const)
			return ok && x.Name == "raceenabled" && c.Pkg() != nil && c.Pkg().Path() == "runtime" &&
				c.Val().Kind() == constant.Bool && !constant.BoolVal(c.Val())
		}
		return false
	}
}
