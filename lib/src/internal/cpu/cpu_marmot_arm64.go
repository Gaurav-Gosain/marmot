// marmot overlay of internal/cpu for arm64: features are not probed (the
// probes are assembly), so most optional features read as absent and the
// standard library takes its portable code paths. HasDIT comes from the C
// core, so that crypto/subtle.WithDataIndependentTiming sets PSTATE.DIT.

package cpu

import _ "unsafe"

// CacheLinePadSize is used to prevent false sharing of cache lines.
const CacheLinePadSize = 128

func doinit() {}

//go:linkname rt_has_dit rt_has_dit
func rt_has_dit() int32

func init() { ARM64.HasDIT = rt_has_dit() != 0 }
