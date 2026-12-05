package codegen

import (
	"os"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// optKeepRecursion (MARMOT_KEEP_RECURSION=1, opt-in): self-recursive Go
// functions keep a frame per level in -release and -O 2, as gc's do
// (tests/run/frames: frames_calls's recursion). LLVM's TailCallElim turns
// self recursion into a loop unless the function has disable-tail-calls.
var optKeepRecursion = os.Getenv("MARMOT_KEEP_RECURSION") == "1"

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
