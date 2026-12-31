package codegen

import (
	"os"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// Lifetime transforms: every transform that frees or reuses memory or
// changes object lifetime has its own switch and is OFF by default in dev
// and -release until its rule is proved or checked, its checker runs clean
// over tests/run and tests/world, and adversarial tests pass under
// poison-on-free. Switches are environment
// variables set to 1; MARMOT_LIFETIME=all turns every one on.
//
//	MARMOT_REUSE         in-place reuse (rt_free of the old array on append growth)
//	MARMOT_REGIONS       region inference (region clones)
//	MARMOT_FRAME_REGIONS frame regions (region-parametric callees)
//	MARMOT_ALLOCSINK     allocation sinking
//	MARMOT_ESCAPE_SUMMARY heap to stack through escape summaries of callees and
//	                     closures (summary based stack allocation); on by
//	                     default since its gate, =0 turns it off
//	MARMOT_XPKG_ESCAPE   also use summaries of callees in other packages; on by
//	                     default, =0 turns it off
//	MARMOT_ESCAPE_EXT    escape rules added 2026-11-12 (results, variadic, byte
//	                     reads, string ranges, map keys, unsafe builtins, append,
//	                     //go:noescape body-less functions); on by default, =0
//	                     turns it off
//	MARMOT_STACKCONV     frame buffers for string(b), []byte(s) and small make;
//	                     on by default, =0 turns it off
//	MARMOT_CONCATBUF     frame buffers for a+b, a+b+c and longer sums that do
//	                     not escape (concatbuf.go); on by default, =0 turns
//	                     it off
//	MARMOT_BYVALUE       closures capture settled variables by value; on by
//	                     default, =0 turns it off
//	MARMOT_STACKBOX      interface boxes on the stack when the interface value
//	                     does not escape
//	MARMOT_LOOPTEMP      copies of big values made in a loop in a frame slot
//	                     when the copy dies within its iteration (bigval.go);
//	                     on by default, =0 turns it off
//
// Other transforms where a wrong analysis changes behavior, same
// switches and default:
//
//	MARMOT_MAPFUSE       v := m[k]; ...; m[k] = w as one mapassign (m[k] op= x is
//	                     one mapassign in every build, as in gc: mapfuse.go)
//	MARMOT_APPENDMAKE    append(s, make([]T, n)...) without the temporary; on by
//	                     default, =0 turns it off
//	MARMOT_DEFERELIDE    open-coded defers without the _defer record when
//	                     nothing may panic; on by default, =0 turns it off
//	MARMOT_ROCONV        []byte(s) passed to a callee that only reads it aliases
//	                     the string (roconv.go)
//	MARMOT_DEVIRT1       invokes on an interface with one dynamic type use that
//	                     method's summaries (devirt1.go); on by default, =0
//	                     turns it off
//	MARMOT_CTORSLOT      a constructor whose result stays in the caller builds it
//	                     in a slot of the caller's frame (ctorslot.go); on by
//	                     default, =0 turns it off
//	MARMOT_DEADINIT      drop initializers of package variables nothing reads
//	                     (only computations that cannot panic; spec audit;
//	                     verify/ssacheck/deadinit.go); on by default, =0
//	                     turns it off
//	MARMOT_ESC_FIXPOINT  escape summaries take the least fixed point over
//	                     recursion (escape.go summary)
//	MARMOT_ESC_LOCALSTORE a value stored into a frame-local variable whose
//	                     memory is only addressed, stored into and loaded
//	                     escapes only if a loaded value does (escape.go)
//	MARMOT_ESC_CAPTURE   a value stored into a variable that closures capture
//	                     escapes only if a load of it or a capturing closure
//	                     does (esccapture.go); on by default, =0 turns it off
//	MARMOT_ESC_NOESCAPEARGS a value stored into a frame variable whose address
//	                     only goes to body-less //go:noescape functions escapes
//	                     only if a load from it does (gc semantics; the goasm
//	                     adapter frame); MARMOT_GOASM=1 turns it on too
//	MARMOT_NOESCAPEFN    trust internal/abi.NoEscape as gc does: its argument
//	                     does not escape and its result is not followed
//	MARMOT_CTORSLOT_PTR  slot constructors of types with pointers too, with a
//	                     plan that zeroes the slot where its object is dead
//	                     (ctorslotptr.go); on by default, =0 turns it off
//	MARMOT_BIGREAD       a big value load that nothing can write while the value
//	                     is live reads in place, without a copy (bigread.go);
//	                     on by default, =0 turns it off
//	MARMOT_RESULTSLOT    a static call gives frame slots for its big results,
//	                     and a clone of the callee writes them there
//	                     (resultslot.go); on by default, =0 turns it off
//
// What stays on: intraprocedural escape analysis (a value passed to any
// call, other than len, cap, copy and print builtins, escapes).

var lifetimeAll = os.Getenv("MARMOT_LIFETIME") == "all"

func lifetimeOn(name string) bool {
	return lifetimeAll || os.Getenv(name) == "1"
}

// lifetimeDefault is a switch that passed its gate and is on by default;
// setting it to 0 turns it off (MARMOT_LIFETIME=all keeps it on).
func lifetimeDefault(name string) bool {
	return lifetimeAll || os.Getenv(name) != "0"
}

var (
	optReuse        = lifetimeOn("MARMOT_REUSE")
	optRegions      = lifetimeOn("MARMOT_REGIONS")
	optFrameRegions = lifetimeOn("MARMOT_FRAME_REGIONS")
	optAllocSink    = lifetimeOn("MARMOT_ALLOCSINK")
	optEscSummary   = lifetimeDefault("MARMOT_ESCAPE_SUMMARY")
	optXPkgEscape   = lifetimeDefault("MARMOT_XPKG_ESCAPE")
	optEscapeExt    = lifetimeDefault("MARMOT_ESCAPE_EXT")
	optStackConv    = lifetimeDefault("MARMOT_STACKCONV")
	optConcatBuf    = lifetimeDefault("MARMOT_CONCATBUF")
	optByValue      = lifetimeDefault("MARMOT_BYVALUE")
	optStackBox     = lifetimeDefault("MARMOT_STACKBOX")
	optLoopTemp     = lifetimeDefault("MARMOT_LOOPTEMP")
	optMapFuse      = lifetimeOn("MARMOT_MAPFUSE")
	optAppendMake   = lifetimeDefault("MARMOT_APPENDMAKE")
	optDeferElide   = lifetimeDefault("MARMOT_DEFERELIDE")
	optDeadInit     = lifetimeDefault("MARMOT_DEADINIT")
	optROConv       = lifetimeOn("MARMOT_ROCONV")
	optDevirt1      = lifetimeDefault("MARMOT_DEVIRT1")
	optCtorSlot     = lifetimeDefault("MARMOT_CTORSLOT")
	optCtorSlotPtr  = optCtorSlot && lifetimeDefault("MARMOT_CTORSLOT_PTR") && !optAllocSink && !lifetimeOn("MARMOT_EVALORDER")
	optEscFixpoint  = lifetimeDefault("MARMOT_ESC_FIXPOINT")
	optLocalStore   = lifetimeDefault("MARMOT_ESC_LOCALSTORE")
	optEscCapture   = lifetimeDefault("MARMOT_ESC_CAPTURE")
	optNoEscapeFn   = lifetimeDefault("MARMOT_NOESCAPEFN")
	optMapLitAll    = lifetimeDefault("MARMOT_MAPLIT_ALL")
	optEscNoescArgs = lifetimeOn("MARMOT_ESC_NOESCAPEARGS") || os.Getenv("MARMOT_GOASM") == "1"
	optBigRead      = lifetimeDefault("MARMOT_BIGREAD")
	optResultSlot   = lifetimeDefault("MARMOT_RESULTSLOT")
)

// LifetimeEnv lists the switch variables (for cache keys).
var LifetimeEnv = []string{"MARMOT_LIFETIME", "MARMOT_REUSE", "MARMOT_REGIONS", "MARMOT_FRAME_REGIONS",
	"MARMOT_ALLOCSINK", "MARMOT_ESCAPE_SUMMARY", "MARMOT_XPKG_ESCAPE", "MARMOT_ESCAPE_EXT", "MARMOT_STACKCONV", "MARMOT_CONCATBUF", "MARMOT_BYVALUE", "MARMOT_STACKBOX", "MARMOT_LOOPTEMP",
	"MARMOT_MAPFUSE", "MARMOT_APPENDMAKE", "MARMOT_DEFERELIDE", "MARMOT_DEADINIT", "MARMOT_EVALORDER", "MARMOT_NO_EVALORDER", "MARMOT_ROCONV", "MARMOT_DEVIRT1", "MARMOT_CTORSLOT", "MARMOT_CTORSLOT_PTR", "MARMOT_ESC_FIXPOINT", "MARMOT_ESC_LOCALSTORE", "MARMOT_ESC_CAPTURE", "MARMOT_NOESCAPEFN", "MARMOT_MAPLIT_ALL", "MARMOT_ESC_NOESCAPEARGS", "MARMOT_BIGREAD", "MARMOT_RESULTSLOT"}

// LifetimeSummary describes which lifetime transforms are on.
func LifetimeSummary() string {
	var on []string
	for _, k := range LifetimeEnv[1:] {
		if lifetimeOn(k) {
			on = append(on, strings.TrimPrefix(k, "MARMOT_"))
		}
	}
	if len(on) == 0 {
		return "none"
	}
	return strings.Join(on, ",")
}

// parentPkg returns the package of the function that defines v.
func parentPkg(v ssa.Value) *ssa.Package {
	var fn *ssa.Function
	switch x := v.(type) {
	case ssa.Instruction:
		fn = x.Parent()
	case *ssa.Parameter:
		fn = x.Parent()
	case *ssa.FreeVar:
		fn = x.Parent()
	}
	if fn == nil {
		return nil
	}
	if fn.Pkg == nil && fn.Origin() != nil {
		return fn.Origin().Pkg
	}
	return fn.Pkg
}

// summaryAllowed reports whether a caller in the package of v may use the
// escape summary of callee.
func summaryAllowed(v ssa.Value, callee *ssa.Function) bool {
	if !optEscSummary {
		return false
	}
	if optXPkgEscape {
		return true
	}
	cp := callee.Pkg
	if cp == nil && callee.Origin() != nil {
		cp = callee.Origin().Pkg
	}
	vp := parentPkg(v)
	return cp != nil && vp != nil && cp == vp
}
