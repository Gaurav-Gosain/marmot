package main

import (
	"slices"
	"testing"
)

// TestWarmBuildsKeepTheCache: no toolchain times a warm build with -nocache. The toolchains
// that differ only in Env (release-loops, release-spec) once did, so their warm build time was
// the time of a cold build.
func TestWarmBuildsKeepTheCache(t *testing.T) {
	n := 0
	for _, tc := range toolchains() {
		argv := warmArgv(tc, "/root", "./p", "/out")
		if slices.Contains(argv, "-nocache") {
			t.Errorf("%s: the warm build has -nocache: %q", tc.Name, argv)
		}
		if len(tc.Env) > 0 {
			n++
		}
	}
	if n == 0 {
		t.Fatal("no toolchain with Env: the test no longer covers the case it was written for")
	}
}
