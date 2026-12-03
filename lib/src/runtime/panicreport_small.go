// Panic reports for MARMOT_WASM_SMALL=1: only the plain trace, whatever
// MARMOT_OUTPUT says and whether standard error is a terminal. Without
// the tag, panicreport.go also has the human and JSON reports.

//go:build marmot_small

package runtime

const (
	panicPlain = iota
	panicHuman
	panicJSON
)

func panicMode() int { return panicPlain }

func printPanicHuman(p *_panic, goid int64, fp uintptr) {}

func printPanicJSON(p *_panic, goid int64, fp uintptr) {}

// printCapture is always nil here: no report captures print output.
var printCapture *[]byte
