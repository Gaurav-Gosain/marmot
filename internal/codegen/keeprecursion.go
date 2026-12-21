package codegen

import (
	"os"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// keepRecursion (MARMOT_KEEP_RECURSION; =0 turns it off, =1 turns it on):
// self-recursive Go functions keep a frame per level in -release and -O 2,
// as gc's do, so runtime.Caller and runtime.Callers see every level
// (tests/run/frames: caller_tailcall, frames_calls). LLVM's TailCallElim
// turns self recursion into a loop unless the function has
// disable-tail-calls. The loop is faster for double recursion (fib: 1.3 to
// 1.5 times the run time with frames, still 0.78 times go's, which does no
// tail call elimination).
//
// The default is on, except on wasm (GOOS js and wasip1): wasm has no pc
// table, so the kept frames give Callers nothing there, and each level
// costs host stack, which a deep recursion overflows
// (run/sched/deep_recursion_goroutine@release).
func keepRecursion(goarch string) bool {
	switch os.Getenv("MARMOT_KEEP_RECURSION") {
	case "0":
		return false
	case "1":
		return true
	}
	return goarch != "wasm"
}

// selfRecursive reports whether fn calls itself directly.
func selfRecursive(fn *ssa.Function) bool {
	for _, b := range fn.Blocks {
		for _, instr := range b.Instrs {
			if c, ok := instr.(ssa.CallInstruction); ok && c.Common().StaticCallee() == fn {
				return true
			}
		}
	}
	return false
}

// runtimeFrames reports whether fn is in the runtime or an internal
// package, whose frames tracebacks hide (the backend's rule for sibling
// calls).
func runtimeFrames(fn *ssa.Function) bool {
	pkg := fn.Pkg
	if pkg == nil && fn.Origin() != nil {
		pkg = fn.Origin().Pkg
	}
	if pkg == nil {
		return false
	}
	path := pkg.Pkg.Path()
	return path == "runtime" || strings.HasPrefix(path, "runtime/") || strings.HasPrefix(path, "internal/")
}
