//go:build marmot_allocstats

package runtime

import "internal/runtime/exithook"

// Allocation counts at exit, for tests/floors: a program built with the tag
// marmot_allocstats prints, after the other exit hooks,
//
//	marmot: allocstats mallocs=N bytes=M
//
// on standard error (N and M are MemStats.Mallocs and TotalAlloc). The hook
// is a file of its own behind the tag, so a build without the tag has the
// same bytes as before. It only runs at exit, so the counts are those of the
// program without the hook.
func init() {
	exithook.Add(exithook.Hook{F: allocStats, RunOnFailure: true})
}

func allocStats() {
	var m MemStats
	ReadMemStats(&m)
	print("marmot: allocstats mallocs=", m.Mallocs, " bytes=", m.TotalAlloc, "\n")
}
