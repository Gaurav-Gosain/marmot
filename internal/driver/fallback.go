package driver

import (
	"fmt"
	"io"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
)

// fallbackWarnMax is the number of checker fallback warnings a build
// prints; a count line stands for the rest.
const fallbackWarnMax = 10

// reportFallbacks prints a warning for each function that codegen compiled
// without a decision a checker rejected (codegen/fallback.go), at most
// fallbackWarnMax, then the number of the others.
func reportFallbacks(w io.Writer, fbs []codegen.Fallback) {
	// Shared functions can occur in several modules, separated by other
	// warnings in package order. Count unique decisions before truncating.
	seen := make(map[codegen.Fallback]bool)
	var shown int
	for _, fb := range fbs {
		fb.Pkg = ""
		if seen[fb] {
			continue
		}
		seen[fb] = true
		if shown < fallbackWarnMax {
			fmt.Fprintln(w, fb.Message())
			shown++
		}
	}
	if more := len(seen) - shown; more > 0 {
		fmt.Fprintf(w, "marmot: warning: the checkers reject decisions in %d more functions. marmot compiles them without these optimizations.\n", more)
	}
}

func (b *build) reportFallbacks(cg *codegen.Program) {
	if fbs := cg.Fallbacks(); len(fbs) > 0 {
		b.fellBack = true
		reportFallbacks(b.cfg.Stderr, fbs)
	}
}
