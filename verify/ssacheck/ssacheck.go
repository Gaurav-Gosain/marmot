// Package ssacheck re-checks decisions of marmot's frontend (internal/codegen) on the
// x/tools SSA they are made on, with its own implementation of each rule. go/ssa is trusted
// (plan section 2.2); the decision code in internal/codegen is not, and this package shares
// none of it. The frontend calls a checker with its decision while it compiles, so a checker
// sees exactly the SSA the decision was made on (positions in x/tools SSA depend on the
// builder mode and on the release rewrites, so a separate tool that rebuilt the SSA could
// disagree about them).
//
// MARMOT_VERIFY selects the checkers: a comma list of escape, noptr and bigval, or all. A rejected
// decision fails the build with the reason. MARMOT_VERIFY_LOG=FILE appends one line per
// module with the number of decisions checked, so a corpus run can show the checkers ran.
// The checkers only read: the compiled output is the same with MARMOT_VERIFY on or off.
// A cached build does not compile its packages again, so run checked builds with -nocache.
//
// internal/codegen imports this package, so its code links into every marmot binary. It
// must not import internal/codegen: that would be an import cycle, and the checker would
// stop being independent of the code it checks.
package ssacheck

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
)

var enabled = parse(os.Getenv("MARMOT_VERIFY"))

func parse(v string) map[string]bool {
	m := map[string]bool{}
	for w := range strings.SplitSeq(v, ",") {
		if w = strings.TrimSpace(w); w != "" {
			m[w] = true
		}
	}
	return m
}

// On reports whether checker name is selected.
func On(name string) bool { return enabled[name] || enabled["all"] }

// Any reports whether some checker is selected.
func Any() bool { return len(enabled) > 0 }

// Counts holds the decisions checked in one module. Safe for concurrent use.
type Counts struct {
	Escape, EscapeSkipped, Noptr, Bigval atomic.Int64
}

// Log appends the counts of module name to MARMOT_VERIFY_LOG, if set.
func Log(name string, c *Counts) {
	path := os.Getenv("MARMOT_VERIFY_LOG")
	if path == "" {
		return
	}
	fh, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer fh.Close()
	// One write per line: modules finish in parallel, O_APPEND keeps lines whole.
	fmt.Fprintf(fh, "ssacheck %s escape=%d escape_skipped=%d noptr=%d bigval=%d\n", name, c.Escape.Load(), c.EscapeSkipped.Load(), c.Noptr.Load(), c.Bigval.Load())
}
