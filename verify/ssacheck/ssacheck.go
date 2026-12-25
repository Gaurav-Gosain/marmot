// Package ssacheck re-checks decisions of marmot's frontend (internal/codegen) on the
// x/tools SSA they are made on, with its own implementation of each rule. go/ssa is trusted
// (plan section 2.2); the decision code in internal/codegen is not, and this package shares
// none of it. The frontend calls a checker with its decision while it compiles, so a checker
// sees exactly the SSA the decision was made on (positions in x/tools SSA depend on the
// builder mode and on the release rewrites, so a separate tool that rebuilt the SSA could
// disagree about them).
//
// MARMOT_PASSCHECK selects the checkers: a comma list of escape, noptr and bigval, all, or 0
// for none. Unset, -release builds run escape, noptr and bigval, and other builds none. A
// rejected decision inside one function makes the compiler build that function again without
// the optimization and print a warning (internal/codegen fallback.go). A rejected decision
// that crosses functions, or any reject under MARMOT_PASSCHECK_STRICT=1 (the test harnesses),
// fails the build as an internal error. MARMOT_PASSCHECK_LOG=FILE appends one line per module
// with the number of decisions checked, so a corpus run can show the checkers ran. When no
// checker rejects, the compiled output is the same with the checkers on or off.
// A cached build does not compile its packages again, so run checked builds with -nocache.
//
// internal/codegen imports this package, so its code links into every marmot binary. It
// must not import internal/codegen: that would be an import cycle, and the checker would
// stop being independent of the code it checks.
package ssacheck

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
)

// EnvVar is the switch that selects the checkers.
const EnvVar = "MARMOT_PASSCHECK"

// ReleaseDefault is what -release builds run when Env is unset.
const ReleaseDefault = "escape,noptr,bigval"

// Set is the checkers one compile runs.
type Set struct{ m map[string]bool }

// Select returns the checkers for value v of EnvVar (set reports whether it is set) in a build
// that is -release or not.
func Select(v string, set, release bool) Set {
	if !set && release {
		v = ReleaseDefault
	}
	s := Set{m: map[string]bool{}}
	for w := range strings.SplitSeq(v, ",") {
		if w = strings.TrimSpace(w); w != "" && w != "0" {
			s.m[w] = true
		}
	}
	return s
}

// Known are the values Select understands.
var Known = []string{"escape", "noptr", "bigval", "all", "0"}

// Unknown returns the names in value v of EnvVar that Select does not know. "0" is known
// anywhere in the list and selects nothing, so "escape,0" runs escape.
func Unknown(v string) []string {
	var out []string
	for w := range strings.SplitSeq(v, ",") {
		if w = strings.TrimSpace(w); w != "" && !slices.Contains(Known, w) {
			out = append(out, w)
		}
	}
	return out
}

// FromEnv is Select with the value of EnvVar.
func FromEnv(release bool) Set {
	v, set := os.LookupEnv(EnvVar)
	return Select(v, set, release)
}

// On reports whether checker name is selected.
func (s Set) On(name string) bool { return s.m[name] || s.m["all"] }

// Any reports whether some checker is selected.
func (s Set) Any() bool { return len(s.m) > 0 }

// Reject is the text of a build failure for a rejected decision: what failed, that it is a
// compiler bug, and how to build anyway.
func Reject(checker, why string) string {
	why = strings.TrimRight(strings.TrimSpace(why), ".")
	return fmt.Sprintf("internal error: the %s checker rejects %s. This is a compiler bug. Report it. "+
		"To build without the checkers, set %s=0. The output can then be wrong.", checker, why, EnvVar)
}

// Counts holds the decisions checked in one module. Safe for concurrent use.
type Counts struct {
	Escape, EscapeSkipped, Defer, DeferElide, DeadInit, Region, Buf, ROConv, ByValue, Noptr, Bigval, BigRead, StaticLoad, MapLit, AppendMake, MapFuse atomic.Int64
}

// Log appends the counts of module name to MARMOT_PASSCHECK_LOG, if set.
func Log(name string, c *Counts) {
	path := os.Getenv(EnvVar + "_LOG")
	if path == "" {
		return
	}
	fh, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer fh.Close()
	// One write per line: modules finish in parallel, O_APPEND keeps lines whole.
	fmt.Fprintf(fh, "ssacheck %s escape=%d escape_skipped=%d defer=%d region=%d buf=%d roconv=%d byvalue=%d noptr=%d bigval=%d bigread=%d deferelide=%d deadinit=%d staticload=%d maplit=%d appendmake=%d mapfuse=%d\n", name, c.Escape.Load(), c.EscapeSkipped.Load(), c.Defer.Load(), c.Region.Load(), c.Buf.Load(), c.ROConv.Load(), c.ByValue.Load(), c.Noptr.Load(), c.Bigval.Load(), c.BigRead.Load(), c.DeferElide.Load(), c.DeadInit.Load(), c.StaticLoad.Load(), c.MapLit.Load(), c.AppendMake.Load(), c.MapFuse.Load())
}
