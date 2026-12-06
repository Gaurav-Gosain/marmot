//go:build !marmot

package main

import (
	"fmt"
	"os"
	"runtime/metrics"
	"runtime/pprof"
	"time"
)

// startProfile writes a CPU profile to $MARMOT_CPUPROFILE and, when the
// returned function runs, an allocation profile to $MARMOT_MEMPROFILE.
// $MARMOT_MEMPROFILE_PEAK gets the heap profile at the largest live heap of the
// run (see peakHeap).
func startProfile() (stop func()) {
	cpu := os.Getenv("MARMOT_CPUPROFILE")
	mem := os.Getenv("MARMOT_MEMPROFILE")
	if peak := os.Getenv("MARMOT_MEMPROFILE_PEAK"); peak != "" {
		go peakHeap(peak, 100*time.Millisecond)
	}
	if cpu != "" {
		if f, err := os.Create(cpu); err == nil {
			if pprof.StartCPUProfile(f) != nil {
				cpu = ""
			}
		} else {
			cpu = ""
		}
	}
	return func() {
		if cpu != "" {
			pprof.StopCPUProfile()
		}
		if mem != "" {
			if f, err := os.Create(mem); err == nil {
				err := pprof.Lookup("allocs").WriteTo(f, 0)
				if cerr := f.Close(); err == nil {
					err = cerr
				}
				if err != nil {
					fmt.Fprintln(os.Stderr, "marmot: MARMOT_MEMPROFILE:", err)
				}
			}
		}
	}
}

// peakHeap writes the heap profile to file each time the live heap after a
// collection (/gc/heap/live:bytes, the heap that the profile's in-use numbers
// describe) has grown 5% past the last one written, so the file holds the
// holders at the peak of the run; a profile written at exit shows the heap
// after most of it was freed. Each write goes to a temporary file that is then
// renamed. It runs until the process exits.
func peakHeap(file string, every time.Duration) {
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	var written uint64
	for {
		time.Sleep(every)
		metrics.Read(s)
		if s[0].Value.Kind() != metrics.KindUint64 {
			return
		}
		live := s[0].Value.Uint64()
		if live <= written+written/20 {
			continue
		}
		tmp := file + ".tmp"
		f, err := os.Create(tmp)
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot: MARMOT_MEMPROFILE_PEAK:", err)
			return
		}
		err = pprof.Lookup("heap").WriteTo(f, 0)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Rename(tmp, file)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot: MARMOT_MEMPROFILE_PEAK:", err)
			return
		}
		written = live
	}
}
