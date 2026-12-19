package driver

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
)

// fallbackWarnMax is the number of checker fallback warnings a build
// prints; a count line stands for the rest.
const fallbackWarnMax = 10

// reportFallbacks prints a warning for each function that codegen compiled
// without a decision a checker rejected (codegen/fallback.go), at most
// fallbackWarnMax, then the number of the others.
func reportFallbacks(w io.Writer, fbs []codegen.Fallback) {
	for i, fb := range fbs {
		if i == fallbackWarnMax {
			fmt.Fprintf(w, "marmot: warning: the checkers reject decisions in %d more functions. marmot compiles them without these optimizations.\n", len(fbs)-i)
			return
		}
		fmt.Fprintln(w, fb.Message())
	}
}

// forgetFallbacks makes the cached MLIR of each package with a fallback a
// miss, by removing the check file of its first part (cachedParts reads
// that one first). The next build generates the package again, so it
// prints the warning again, and a MARMOT_PASSCHECK_STRICT=1 build fails.
func (b *build) forgetFallbacks(fbs []codegen.Fallback, names []string, keys []string, cacheable func(int) bool) {
	pkgs := map[string]bool{}
	for _, fb := range fbs {
		pkgs[fb.Pkg] = true
	}
	for i, name := range names {
		if pkgs[name] && cacheable(i) {
			_ = os.Remove(filepath.Join(b.cfg.Root, "build", "cache", "mlir", keys[i]+".mlir.ck"))
		}
	}
}
