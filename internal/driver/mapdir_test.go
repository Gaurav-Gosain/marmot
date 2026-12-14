package driver

import (
	"runtime"
	"testing"
)

// An init snapshot build under MARMOT_MAPDIR=1 would let snap.c write
// map.go's hmap offsets into the directory map's header.
func TestMapdirNoInitSnapshot(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no init snapshot on", runtime.GOOS)
	}
	t.Setenv("MARMOT_INIT_SNAPSHOT", "1")
	for _, v := range []string{"MARMOT_TRACE_V2", "MARMOT_MSAMPLE"} {
		t.Setenv(v, "")
	}
	b := &build{goos: runtime.GOOS, goarch: runtime.GOARCH, cfg: Config{Emit: "exe"}}
	t.Setenv("MARMOT_MAPDIR", "")
	if !b.initSnapshot() {
		t.Fatal("no init snapshot without MARMOT_MAPDIR: the test does not reach the check")
	}
	t.Setenv("MARMOT_MAPDIR", "1")
	if b.initSnapshot() {
		t.Fatal("init snapshot with MARMOT_MAPDIR=1: snap.c writes map.go's hmap offsets")
	}
}
