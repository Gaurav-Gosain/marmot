package main

import (
	"os"
	"runtime"
	"testing"
	"time"
)

// allocEnv makes the test binary allocate and touch allocMB MiB and exit (see TestMain).
const (
	allocEnv = "BENCH_TEST_ALLOC"
	allocMB  = 256
)

func TestMain(m *testing.M) {
	if os.Getenv(allocEnv) == "1" {
		b := make([]byte, allocMB<<20)
		for i := 0; i < len(b); i += 4096 {
			b[i] = 1
		}
		runtime.KeepAlive(b)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// TestTimeBuildPeakRSS checks that build_peak_rss_bytes sees a process that the build command
// starts (as the marmot driver starts its backends): sh runs this test binary, which allocates
// 256 MiB. The peak must be at least that, and a build command that allocates nothing must
// report much less.
func TestTimeBuildPeakRSS(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	env := append(os.Environ(), allocEnv+"=1")
	_, peak, err := timeBuild([]string{"sh", "-c", "\"$0\"; true", exe}, dir, "", 1, 0, env, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if peak < (allocMB-8)<<20 {
		t.Errorf("peak %d MiB with a child that allocates %d MiB", peak>>20, allocMB)
	}
	_, small, err := timeBuild([]string{"sh", "-c", "true"}, dir, "", 1, 0, os.Environ(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if small >= peak/2 {
		t.Errorf("peak %d MiB for sh -c true, %d MiB with the allocating child", small>>20, peak>>20)
	}
}
