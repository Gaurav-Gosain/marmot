package codegen

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"golang.org/x/tools/go/ssa"

	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
)

// Checker fallback. A per-compile checker (verify/ssacheck) that rejects a
// decision of one function no longer fails the build: the module is
// generated again with that kind of decision off in that function (the path
// its MARMOT_X=0 switch takes, which needs no checking), and the build
// reports the function (Program.Fallbacks). A reject in the second pass is
// an internal error, so the retry never loops. MARMOT_PASSCHECK_STRICT=1
// keeps the old failure: our test runs set it, so a fallback never hides a
// compiler bug there.
//
// Only decisions local to one function fall back. A capture by value
// (the closure and every function that builds it must agree, and a
// constructor can be inlined in another module), a big value copy, an
// address in a runtime integer, a pointer-free variable and a dropped
// initializer stay build failures.

// A family is a kind of decision that can be turned off in one function.
type family uint16

const (
	famStack       family = 1 << iota // heap values in the frame (stackAllocs)
	famRegion                         // region calls (region.go)
	famFrameRegion                    // frame region calls (frameregion.go)
	famDeferRec                       // defer records in the frame (defer.go)
	famOpenDefer                      // open defers (opendefer.go)
	famFrameBuf                       // frame buffers (stackconv.go)
	famROConv                         // []byte(s) views of a string
	famBigRead                        // big values read in place (bigread.go)
)

// Fallback is a function compiled without a kind of decision that a
// checker rejected.
type Fallback struct {
	Pkg     string // the module name: an import path, or marmot:instances
	Func    string // ssa.Function.String
	Pos     string // file:line of the function
	Checker string // escape, bigval
	What    string // the decision and the checker's reasons
}

// Message is the warning for the fallback, one line.
func (fb Fallback) Message() string {
	what := fb.What
	if len(what) > 300 {
		what = what[:300] + "..."
	}
	at := ""
	if fb.Pos != "" {
		at = " (" + fb.Pos + ")"
	}
	return fmt.Sprintf("marmot: warning: the %s checker rejects %s in %s%s. marmot compiles %s without this optimization. "+
		"This is a compiler bug. Report it at %s.", fb.Checker, what, fb.Func, at, fb.Func, IssuePage)
}

// IssuePage is where users report compiler bugs.
const IssuePage = "https://github.com/Gaurav-Gosain/marmot/issues"

// fallbackReq is the panic of a rejected decision that can fall back.
type fallbackReq struct {
	fn  *ssa.Function
	fam family
	fb  Fallback
}

// fallbackErr is the result of a module that has fallbacks: the caller
// generates it again (withFallback). Its text is that of the hard failure.
type fallbackErr struct{ reqs []fallbackReq }

func (e *fallbackErr) Error() string {
	var s []string
	for _, q := range e.reqs {
		s = append(s, q.fb.Func+": "+ssacheck.Reject(q.fb.Checker, q.fb.What))
	}
	return strings.Join(s, "\n")
}

// safe reports whether decisions of family fam are off in this function.
func (f *funcGen) safe(fam family) bool { return f.fn != nil && f.m.safe[f.fn]&fam != 0 }

// reject handles a decision that checker rejects (why is the decision,
// bad the checker's reasons). With fam 0, or strict, or in the second pass,
// it fails the build as before.
func (f *funcGen) reject(fam family, checker, why string, bad []string) {
	what := why + ": " + strings.Join(bad, "; ")
	if fam == 0 || f.m.p.strict || f.m.retry || f.fn == nil {
		f.fail(f.fn.Pos(), "%s", ssacheck.Reject(checker, what))
	}
	pos := ""
	if p := f.m.p.fset.Position(f.fn.Pos()); p.IsValid() {
		pos = fmt.Sprintf("%s:%d", p.Filename, p.Line)
	}
	panic(&fallbackReq{fn: f.fn, fam: fam, fb: Fallback{Func: f.fn.String(), Pos: pos, Checker: checker, What: what}})
}

// recovered handles r, the panic of generating fn: a compile error is
// recorded, a fallback request is kept for the retry. It reports whether r
// was one of those.
func (m *moduleGen) recovered(r any) bool {
	switch e := r.(type) {
	case *Error:
		m.errorf(e)
		return true
	case *fallbackReq:
		m.fb = append(m.fb, *e)
		return true
	}
	return false
}

// withFallback runs gen, which generates one module with the families in
// safe off. When the module has fallbacks, it runs gen again with those
// families off in their functions and records the fallbacks.
func (p *Program) withFallback(gen func(safe map[*ssa.Function]family) (Module, error)) (Module, error) {
	mod, err := gen(nil)
	var fe *fallbackErr
	if !errors.As(err, &fe) {
		return mod, err
	}
	safe := map[*ssa.Function]family{}
	for _, q := range fe.reqs {
		safe[q.fn] |= q.fam
	}
	mod, err = gen(safe)
	if err != nil {
		return mod, err
	}
	p.fbMu.Lock()
	for _, q := range fe.reqs {
		q.fb.Pkg = mod.Name
		p.fallbacks = append(p.fallbacks, q.fb)
	}
	p.fbMu.Unlock()
	return mod, nil
}

// Fallbacks returns the functions this program compiled without a decision
// a checker rejected, sorted, one per function and kind of decision.
func (p *Program) Fallbacks() []Fallback {
	p.fbMu.Lock()
	out := slices.Clone(p.fallbacks)
	p.fbMu.Unlock()
	slices.SortFunc(out, func(a, b Fallback) int {
		return strings.Compare(a.Pkg+"\x00"+a.Func+"\x00"+a.What, b.Pkg+"\x00"+b.Func+"\x00"+b.What)
	})
	// A shared function can repeat in the modules that define it.
	return slices.CompactFunc(out, func(a, b Fallback) bool { return a.Func == b.Func && a.What == b.What })
}

// fallbackState is the Program's record of fallbacks.
type fallbackState struct {
	fbMu      sync.Mutex
	fallbacks []Fallback
	// strict is MARMOT_PASSCHECK_STRICT=1.
	strict bool
	// testReject is MARMOT_TEST_PASSCHECK_REJECT=FUNC: the stack decision
	// check of the function named FUNC (ssa.Function.String), or of every
	// function for *, rejects, so a test can force a fallback without a
	// wrong decision.
	testReject string
}

func newFallbackState() fallbackState {
	return fallbackState{
		strict:     os.Getenv("MARMOT_PASSCHECK_STRICT") == "1",
		testReject: os.Getenv("MARMOT_TEST_PASSCHECK_REJECT"),
	}
}
