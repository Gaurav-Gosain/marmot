package rtcov

import "unsafe"

// Coverage counters of programs built with -cover (driver cover.go). gc's
// linker puts every counter variable between runtime.covctrs and
// ecovctrs, and the runtime gives them to internal/coverage/cfile. marmot
// has no such section on every target: each covered package registers its
// counter arrays at init (marmotAddCovCounters), and cfile reads them
// through getCovCounterList. The list is here, not in the runtime, so a
// program without coverage does not change: only programs that link the
// coverage packages have it.

var marmotCounters []CovCounterBlob

// marmotAddCovCounters registers the n counters at p (a package's counter
// array, from its generated init file).
func marmotAddCovCounters(p unsafe.Pointer, n int) {
	marmotCounters = append(marmotCounters, CovCounterBlob{Counters: (*uint32)(p), Len: uint64(n)})
}

//go:linkname marmotCovCounterList internal/coverage/cfile.getCovCounterList
func marmotCovCounterList() []CovCounterBlob {
	return marmotCounters
}
