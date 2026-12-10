package driver

import (
	"fmt"
	"go/types"
	"io"
	"os"
	"sort"

	"github.com/Gaurav-Gosain/marmot/internal/target"
	"github.com/Gaurav-Gosain/marmot/internal/wasmcast"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// reportWasmCasts writes to w, one line each, the conversions in prog whose
// pointer types agree in size with gc and not on wasm (internal/wasmcast).
// MARMOT_WASMCAST=1 asks for it on a wasm build. The report covers the
// functions that have SSA bodies in this build: a build that takes packages
// from the cache (tier 1) sees only the packages it compiles.
func reportWasmCasts(w io.Writer, prog *ssa.Program) {
	wasm, gc := target.Sizes("wasm"), types.SizesFor("gc", "amd64")
	seen := map[string]bool{}
	var lines []string
	checked := 0
	for fn := range ssautil.AllFunctions(prog) {
		if len(fn.Blocks) > 0 {
			checked++
		}
		for _, f := range wasmcast.Check(fn, wasm, gc) {
			l := fmt.Sprintf("%s: wasm layout: %s", prog.Fset.Position(f.Pos), f)
			if !seen[l] {
				seen[l] = true
				lines = append(lines, l)
			}
		}
	}
	sort.Strings(lines)
	for _, l := range lines {
		fmt.Fprintln(w, l)
	}
	fmt.Fprintf(w, "wasm layout: %d conversions in %d functions\n", len(lines), checked)
}

func wasmCastReport(goarch string) bool {
	return goarch == "wasm" && os.Getenv("MARMOT_WASMCAST") == "1"
}
