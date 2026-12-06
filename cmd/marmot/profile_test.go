//go:build !marmot

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"testing"
	"time"
)

// peakHeap writes the heap profile when the live heap grows: after a 64 MiB live allocation
// and a collection, the file exists and holds a heap profile.
func TestPeakHeap(t *testing.T) {
	file := filepath.Join(t.TempDir(), "peak.pprof")
	runtime.MemProfileRate = 4096
	go peakHeap(file, 10*time.Millisecond)
	keep := make([]byte, 64<<20)
	for i := range keep {
		keep[i] = 1
	}
	runtime.GC()
	var st os.FileInfo
	var err error
	for range 200 {
		if st, err = os.Stat(file); err == nil && st.Size() > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	runtime.KeepAlive(keep)
	if err != nil || st.Size() == 0 {
		t.Fatalf("no heap profile at %s: %v", file, err)
	}
	if pprof.Lookup("heap") == nil {
		t.Fatal("no heap profile")
	}
}
