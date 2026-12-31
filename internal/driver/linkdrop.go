package driver

import (
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"weak"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"github.com/Gaurav-Gosain/marmot/internal/loader"
)

// The program is dropped when its modules are written (run1): the backend
// and the link tools run in other processes while the driver waits, and the
// driver's heap is no use to them. A release build of tuios held 2.6 to 3.4 GB
// for the 400 s of its backend, which takes 1.8 GB. A tuios learn build for -target web ran out of memory at 7.4 GB
// in the link step, with wasm-opt at 4.7 GB and the driver still at 2.6 GB
// (12-09): the loader program, its SSA program and the codegen program were
// reachable to the end of run1, and Go gives freed heap back to the system
// slowly, so even the dead part stayed in the driver's RSS.

// freeProgramMin is the heap in use above which freeProgram collects and
// gives the free memory back. A small build's heap is not worth a forced
// collection.
const freeProgramMin = 256 << 20

// freeProgram collects the dropped program and returns the free heap to the
// system (debug.FreeOSMemory), when the heap in use is large enough for it
// to matter. With the program dropped the live heap is small, so the
// collection is short.
func freeProgram(logf func(string, ...any)) {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 || s[0].Value.Uint64() < freeProgramMin {
		return
	}
	before := s[0].Value.Uint64()
	debug.FreeOSMemory()
	metrics.Read(s)
	logf("freed the program: heap %s -> %s", fmtMB(int64(before)), fmtMB(int64(s[0].Value.Uint64())))
}

// linkDropCheck, set by a test, gets how many parts of the program it
// watched and the names of those still reachable right before the link
// (after the drop and a collection). It must get none.
var linkDropCheck func(watched int, reachable []string)

// weakRefs returns, for the loader program, its SSA program and the codegen
// program, a check that reports whether it is still reachable. The module
// texts are not watched: spill drops each text as soon as its module is
// written, so none is left at the link.
func weakRefs(lp *loader.Program, cg *codegen.Program) []func() (string, bool) {
	ref := func(name string, w func() bool) func() (string, bool) {
		return func() (string, bool) { return name, w() }
	}
	var out []func() (string, bool)
	if lp != nil {
		wl := weak.Make(lp)
		out = append(out, ref("loader program", func() bool { return wl.Value() != nil }))
		if lp.SSA != nil {
			ws := weak.Make(lp.SSA)
			out = append(out, ref("SSA program", func() bool { return ws.Value() != nil }))
		}
	}
	if cg != nil {
		wc := weak.Make(cg)
		out = append(out, ref("codegen program", func() bool { return wc.Value() != nil }))
	}
	return out
}

// stillReachable collects twice (a weak pointer is cleared when its object
// is found unreachable) and returns the names of the parts still alive.
func stillReachable(alive []func() (string, bool)) []string {
	runtime.GC()
	runtime.GC()
	var out []string
	for _, a := range alive {
		if name, ok := a(); ok {
			out = append(out, name)
		}
	}
	return out
}
