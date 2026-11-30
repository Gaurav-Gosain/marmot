package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// The trace build (MARMOT_TRACE_V2=1) under the patterns that broke it:
// testdata/tracestress with concurrent GC (MARMOT_WB=cards, MARMOT_GC_CONC=1)
// and a short generation, in O2 and -release, on 1 and on 4 Ps, three runs
// each. Every trace must parse with go tool trace -d=parsed (the ordering
// checks of the Go trace reader), and every run must end within 2 minutes.
// Builds the driver from this tree over MARMOT_ROOT (default: this checkout),
// which needs the trace build of the runtime core (make -C runtime/core tracev2).
func TestTraceV2Stress(t *testing.T) {
	if testing.Short() || os.Getenv("MARMOT_TEST_SLOW") != "1" {
		t.Skip("builds and traces a program 12 times (2 to 4 min): set MARMOT_TEST_SLOW=1 to run it")
	}
	if runtime.GOOS != "linux" {
		t.Skip("the trace build is checked on Linux")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "lib", "tracev2", "librtcore.a")); err != nil {
		t.Skip("no trace build of the runtime core: run make -C runtime/core tracev2")
	}
	dir := t.TempDir()
	marmot := filepath.Join(dir, "marmot")
	if out, err := exec.Command("go", "build", "-o", marmot, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	src, err := filepath.Abs(filepath.Join("testdata", "tracestress"))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []struct {
		name  string
		flags []string
	}{{"O2", []string{"-O", "2"}}, {"release", []string{"-release"}}} {
		exe := filepath.Join(dir, "stress-"+mode.name)
		c := exec.Command(marmot, append(append([]string{"build"}, mode.flags...), "-o", exe, ".")...)
		c.Dir = src
		c.Env = append(os.Environ(), "MARMOT_ROOT="+root, "MARMOT_DAEMON=0", "MARMOT_TIER1=0", "CGO_ENABLED=0",
			"MARMOT_TRACE_V2=1", "MARMOT_WB=cards")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("marmot build %v: %v\n%s", mode.flags, err, out)
		}
		for _, procs := range []int{1, 4} {
			for run := 1; run <= 3; run++ {
				name := fmt.Sprintf("%s/p%d/%d", mode.name, procs, run)
				trace := filepath.Join(dir, fmt.Sprintf("%s-p%d-%d.trace", mode.name, procs, run))
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				r := exec.CommandContext(ctx, exe, trace)
				r.Env = append(os.Environ(), "MARMOT_GC_CONC=1", "MARMOT_TRACE_PERIOD=40", fmt.Sprintf("GOMAXPROCS=%d", procs))
				out, err := r.CombinedOutput()
				timedOut := ctx.Err() != nil
				cancel()
				if timedOut {
					t.Fatalf("%s: no end after 2 minutes (a hang)\n%s", name, out)
				}
				if err != nil {
					t.Fatalf("%s: %v\n%s", name, err, out)
				}
				if p, err := exec.Command("go", "tool", "trace", "-d=parsed", trace).CombinedOutput(); err != nil {
					tail := p
					if len(tail) > 2000 {
						tail = tail[len(tail)-2000:]
					}
					t.Errorf("%s: go tool trace -d=parsed: %v\n%s", name, err, tail)
				}
			}
		}
	}
}
