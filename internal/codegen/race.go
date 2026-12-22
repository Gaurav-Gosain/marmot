package codegen

import (
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// raceNoInstrument are the packages whose memory accesses -race leaves
// alone: gc's runtimePkgs and extraNoInstrumentPkgs (cmd/internal/objabi,
// pkgspecial.go of go1.27), with internal/bytealg instrumented as gc does,
// plus marmot's runtime-only internal/rtabi. Packages under
// internal/runtime/ and runtime/internal/ are runtime packages too.
//
// The bodies of sync, sync/atomic and internal/sync are not instrumented
// either (gc's NoRacePkgs: walk's instrument skips them): they synchronize
// through annotations and atomics, and their plain reads of lock words
// would be reported. Their atomics still reach the race runtime: LLVM's
// pass instruments atomic operations in every function, with or without
// sanitize_thread, as gc's sync/atomic assembly calls the race runtime.
var raceNoInstrument = map[string]bool{
	"sync": true, "sync/atomic": true, "internal/sync": true,
	"runtime": true, "runtime/race": true, "runtime/msan": true, "runtime/asan": true,
	"internal/abi": true, "internal/byteorder": true, "internal/chacha8rand": true,
	"internal/coverage/rtcov": true, "internal/cpu": true, "internal/goarch": true,
	"internal/godebugs": true, "internal/goexperiment": true, "internal/goos": true,
	"internal/profilerecord": true, "internal/strconv": true, "internal/stringslite": true,
	"internal/rtabi": true,
}

// raceInstrumented reports whether -race instruments fn's memory accesses.
// gc decides by package. An instance of a generic function counts as its
// origin's package (gc uses the package that compiles the instance): an
// atomic.Pointer[T] method stays as instrumented as sync/atomic, wherever
// it is instantiated. A wrapper or thunk without a package counts as the
// package of the method it calls.
func raceInstrumented(fn *ssa.Function) bool {
	if o := fn.Origin(); o != nil {
		fn = o
	}
	var path string
	switch {
	case fn.Pkg != nil && fn.Pkg.Pkg != nil:
		path = fn.Pkg.Pkg.Path()
	case fn.Object() != nil && fn.Object().Pkg() != nil:
		path = fn.Object().Pkg().Path()
	default:
		return false // synthetic functions of no package
	}
	if raceNoInstrument[path] {
		return false
	}
	return !strings.HasPrefix(path, "runtime/internal/") && !strings.HasPrefix(path, "internal/runtime/")
}

// raceMapCall names the runtime map functions that annotate the map header
// as a read or a write of the program (map.go), as gc's racereadpc and
// racewritepc in its map functions.
var raceMapCall = map[string]bool{
	"mapaccess1": true, "mapaccess2": true, "mapassign": true, "mapdelete": true,
	"maplen": true, "mapclear": true, "mapiterstart": true, "mapiternext": true,
	"mapaccess1_fast32": true, "mapaccess2_fast32": true, "mapassign_fast32": true, "mapdelete_fast32": true,
	"mapaccess1_fast64": true, "mapaccess2_fast64": true, "mapassign_fast64": true, "mapdelete_fast64": true,
	"mapaccess1_fast128": true, "mapaccess2_fast128": true, "mapassign_fast128": true, "mapdelete_fast128": true,
	"mapaccess1_faststr": true, "mapaccess2_faststr": true, "mapassign_faststr": true, "mapdelete_faststr": true,
	"mapaccess_faststr_bytes": true, "mapkeys_faststr": true, "mapentries_faststr": true,
	"mapassign_faststr_bytes": true,
}

// raceRuntimeFunc reports whether fn belongs to the runtime. Under -race, a
// map operation of the runtime runs between raceSkip(1) and raceSkip(-1):
// the runtime keeps its own tables in Go maps (weak pointers, pins, synctest
// associations, finalizers) under runtime locks, which the race detector
// does not see, so the annotations of map.go would report those maps as
// racing. gc's runtime keeps such tables in specials and other structures
// that make no annotations. A map operation of any other package, sync and
// internal/godebugs included, stays annotated, as in gc. So does a runtime
// function with a map parameter (syscall.runtimeClearenv reads syscall's
// env map): its maps belong to the caller.
func raceRuntimeFunc(fn *ssa.Function) bool {
	if fn == nil {
		return false
	}
	if o := fn.Origin(); o != nil {
		fn = o
	}
	var path string
	switch {
	case fn.Pkg != nil && fn.Pkg.Pkg != nil:
		path = fn.Pkg.Pkg.Path()
	case fn.Object() != nil && fn.Object().Pkg() != nil:
		path = fn.Object().Pkg().Path()
	default:
		return false
	}
	if path != "runtime" && !strings.HasPrefix(path, "runtime/internal/") && !strings.HasPrefix(path, "internal/runtime/") {
		return false
	}
	params := fn.Signature.Params()
	for i := 0; i < params.Len(); i++ {
		if _, ok := params.At(i).Type().Underlying().(*types.Map); ok {
			return false
		}
	}
	return true
}

// raceAtomicsOnly reports whether -race keeps only the atomic operations of
// fn: sync, sync/atomic and internal/sync, whose atomics are the
// synchronization the race runtime must see (gc's sync/atomic calls the race
// runtime). The runtime's own atomics are not reported, as in gc, where the
// runtime is not instrumented: an atomic load of a channel position would
// otherwise order accesses that gc treats as racing.
func raceAtomicsOnly(fn *ssa.Function) bool {
	if o := fn.Origin(); o != nil {
		fn = o
	}
	if fn.Pkg == nil || fn.Pkg.Pkg == nil {
		return false
	}
	switch fn.Pkg.Pkg.Path() {
	case "sync", "sync/atomic", "internal/sync":
		return true
	}
	return false
}

// raceSelfStore reports whether st stores back the value just loaded from
// the same address, with nothing in between that can write memory: the
// x = x a return with named results makes (return a, 10 when a is a named
// result). gc does not emit that store (issue 4014), so under -race neither
// does marmot: an instrumented write there races with a goroutine that only
// reads a.
func raceSelfStore(st *ssa.Store) bool {
	ld, ok := st.Val.(*ssa.UnOp)
	if !ok || ld.Op != token.MUL || ld.X != st.Addr || ld.Block() != st.Block() {
		return false
	}
	seen := false
	for _, in := range st.Block().Instrs {
		if in == ssa.Instruction(ld) {
			seen = true
			continue
		}
		if in == ssa.Instruction(st) {
			return seen
		}
		if !seen {
			continue
		}
		switch in := in.(type) {
		case *ssa.Store, *ssa.Call, *ssa.Go, *ssa.Defer, *ssa.MapUpdate, *ssa.Send,
			*ssa.Select, *ssa.RunDefers, *ssa.Panic:
			return false
		case *ssa.UnOp:
			if in.Op == token.ARROW { // a receive synchronizes
				return false
			}
		}
	}
	return false
}
