package runtime

import "unsafe"

// Coverage counters of programs built with -cover (driver cover.go). gc's
// linker puts every counter variable between runtime.covctrs and
// ecovctrs; marmot has no such section on every target, so each covered
// package registers its counter arrays at init, and
// internal/coverage/cfile reads them through getCovCounterList.

// covCounterBlob is internal/coverage/rtcov.CovCounterBlob.
type covCounterBlob struct {
	Counters *uint32
	Len      uint64
}

var covCounters []covCounterBlob

// marmotAddCovCounters registers the n counters at p (a package's counter
// array, from its generated init file).
func marmotAddCovCounters(p unsafe.Pointer, n int) {
	covCounters = append(covCounters, covCounterBlob{(*uint32)(p), uint64(n)})
}

//go:linkname coverage_getCovCounterList internal/coverage/cfile.getCovCounterList
func coverage_getCovCounterList() []covCounterBlob {
	return covCounters
}
