package codegen

import "os"

// Panic sites (MARMOT_PANICSITE=1, off by default).
//
// A failed check (nil, bounds, divide, shift, conversion) calls a noreturn
// runtime function. LLVM merges identical calls to it (tail merging, sinking
// of common code), and GoToLLVM gave each function one shared panic block per
// runtime function. A merged call has one pc and so one line in the pc table:
// the panic of every other check reported a wrong line, often the closing
// line of the function (a merged call can lose its location, and the pc table
// then gives the row before it). gc gives each check its own pc.
//
// With the switch the panic functions are nomerge, so LLVM keeps the call of
// each check apart, and GoToLLVM gives each check a panic block of its own.
var optPanicSite = os.Getenv("MARMOT_PANICSITE") == "1"

// panicSiteRuntime are the runtime panic functions that checks call.
var panicSiteRuntime = map[string]bool{
	"panicBounds": true, "panicmem": true,
}

// isPanicSite reports whether calls to fn are kept apart by nomerge.
func isPanicSite(name string, noreturn bool) bool {
	return optPanicSite && (noreturn || panicSiteRuntime[name])
}
