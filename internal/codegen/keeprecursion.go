package codegen

import (
	"os"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// optKeepRecursion (MARMOT_KEEP_RECURSION, on by default; =0 turns it off):
// self-recursive Go functions keep a frame per level in -release and -O 2,
// as gc's do, so runtime.Caller and runtime.Callers see every level
// (tests/run/frames: caller_tailcall, frames_calls). LLVM's TailCallElim
// turns self recursion into a loop unless the function has
// disable-tail-calls. The loop is faster for double recursion (fib: 1.3 to
// 1.5 times the run time with frames, still 0.78 times go's, which does no
// tail call elimination).
var optKeepRecursion = os.Getenv("MARMOT_KEEP_RECURSION") != "0"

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
