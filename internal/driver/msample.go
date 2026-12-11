package driver

import (
	"fmt"
	"os"
	"slices"
)

// The fast-path heap profile is a build-time switch: with MARMOT_MSAMPLE=1
// in the environment of marmot build, the runtime package gets the
// marmot_msample tag (lib/src/runtime/msample_on.go) and the link takes
// build/lib/msample, a runtime core built with RT_MSAMPLE=1 (make -C
// runtime/core msample). Its allocation fast paths count the bytes to the
// next MemProfileRate sample, so each sample is the program's allocation,
// at its own site. Without it the core samples in the allocation slow path
// only. (MARMOT_* variables are in the cache key.)

const msampleTag = "marmot_msample"

// msample reports whether the build links the fast-path heap profile.
func (b *build) msample() bool { return os.Getenv("MARMOT_MSAMPLE") == "1" }

// checkMSample rejects MARMOT_MSAMPLE=1 where there is no such build.
func (b *build) checkMSample() error {
	if !b.msample() {
		return nil
	}
	if b.cfg.Race || b.cfg.Static || b.cross() || b.goarch == "wasm" || b.traceV2() {
		return fmt.Errorf("MARMOT_MSAMPLE=1: only native builds without -race, -static and MARMOT_TRACE_V2 for now (not %s/%s)", b.goos, b.goarch)
	}
	if lib := b.rtLib("librtcore.a"); !fileExists(lib) {
		return fmt.Errorf("MARMOT_MSAMPLE=1: %s is missing; run make -C runtime/core msample", lib)
	}
	return nil
}

// msampleTags adds the tag to tags under MARMOT_MSAMPLE=1.
func (b *build) msampleTags(tags []string) []string {
	if !b.msample() || slices.Contains(tags, msampleTag) {
		return tags
	}
	return append(slices.Clip(tags), msampleTag)
}
