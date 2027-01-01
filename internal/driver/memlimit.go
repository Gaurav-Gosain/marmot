package driver

import (
	"fmt"
	"math"
	"os"
	"path"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
)

// backendJobReserve is the memory kept outside the Go limit for each
// backend job: the backend compiles run in child processes, which the
// cgroup counts but the Go runtime does not. Measured at the peak of cold
// dev builds with 4 jobs (MARMOT_DEBUG_MEMSPLIT probe): the marmot process
// itself holds almost no memory outside Go; its children held at most
// 335 MB for cmd/marmot and 650 MB for tuios, about 160 MB per job.
const backendJobReserve = 192 << 20

var (
	memLimitOnce sync.Once
	memLimitNote string
)

// releaseGCPercent is the heap growth before a collection in a build of the
// go dialect. Its front end holds the whole program and is the largest part
// of the build, and its backend works longer than the collections take: for
// tuios, 50 in place of 100 took 3.8 GB in place of 5.1 and 2 s more of 35,
// with some 200 s of backend after it.
const releaseGCPercent = 50

// setMemoryLimit sets the Go soft memory limit of this process once, from
// the memory the build may use, and logs where the limit came from. Without
// a limit the collector lets the heap grow to twice the live size, which
// in a capped cgroup stalls the build or gets it killed. A limit that binds
// in normal builds costs 20 to 40% CPU (arch-em4: GOMEMLIMIT at 1.5x live),
// so the limit sits just under the cap and binds only near it. A limit or
// GOGC from the environment, or one this process set already, wins.
func (b *build) setMemoryLimit() {
	memLimitOnce.Do(func() {
		var limit int64
		limit, memLimitNote = memoryLimit(os.Getenv, os.ReadFile, maxJobs(), debug.SetMemoryLimit(-1))
		if limit > 0 {
			debug.SetMemoryLimit(limit)
		}
		if b.cfg.Dialect == "go" && os.Getenv("GOGC") == "" {
			debug.SetGCPercent(releaseGCPercent)
		}
	})
	b.logf("%s", memLimitNote)
}

// memoryLimit returns the soft memory limit for a build with jobs backend
// jobs, 0 for none, and a line that names its source. current is the
// process's limit now (math.MaxInt64 when none is set).
func memoryLimit(getenv func(string) string, readFile func(string) ([]byte, error), jobs int, current int64) (int64, string) {
	switch {
	case getenv("GOMEMLIMIT") != "":
		return 0, "memory limit: none set, GOMEMLIMIT is in the environment"
	case getenv("GOGC") != "":
		return 0, "memory limit: none set, GOGC is in the environment"
	case current != math.MaxInt64:
		return 0, "memory limit: none set, the process has one already"
	}
	capBytes, src := memoryCap(readFile)
	if capBytes <= 0 {
		return 0, "memory limit: none set, no cgroup limit or machine memory found"
	}
	reserve := int64(jobs) * backendJobReserve
	limit := max(capBytes-reserve, capBytes/2)
	return limit, fmt.Sprintf("memory limit: %s, from %s %s minus %d backend jobs at %s each", size(limit), src, size(capBytes), jobs, size(backendJobReserve))
}

// memoryCap is the memory the process may use: the smallest memory.max or
// memory.high of its cgroup (v2) and the cgroups above it, else the
// machine's memory. src names the file or "machine memory".
func memoryCap(readFile func(string) ([]byte, error)) (int64, string) {
	var best int64
	src := ""
	if data, err := readFile("/proc/self/cgroup"); err == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			dir, ok := strings.CutPrefix(line, "0::")
			if !ok {
				continue
			}
			for d := path.Clean(dir); ; d = path.Dir(d) {
				for _, name := range []string{"memory.max", "memory.high"} {
					f := path.Join("/sys/fs/cgroup", d, name)
					v, err := readFile(f)
					if err != nil {
						continue
					}
					n, err := strconv.ParseInt(strings.TrimSpace(string(v)), 10, 64)
					if err == nil && n > 0 && (best == 0 || n < best) {
						best, src = n, "cgroup "+f
					}
				}
				if d == "/" {
					break
				}
			}
		}
	}
	if best > 0 {
		return best, src
	}
	if mb := totalMemMB(); mb > 0 {
		return mb << 20, "machine memory"
	}
	return 0, ""
}

// size formats n bytes as GiB with one decimal, or as MiB below 1 GiB.
func size(n int64) string {
	if n < 1<<30 {
		return strconv.FormatInt(n>>20, 10) + " MiB"
	}
	return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) + " GiB"
}

// textBudget bounds the module text that code generation holds in flight
// (codegen.Options.TextBudget): 1/32 of the soft memory limit, at least
// 128 MiB; none without a limit. tuios held up to 330 MB of text in flight
// (arch-mt1); at the 8 GB cap the budget is about 190 MB.
func (b *build) textBudget() int64 {
	limit := debug.SetMemoryLimit(-1)
	if limit == math.MaxInt64 {
		b.logf("text budget: none, no memory limit")
		return 0
	}
	n := max(limit/32, 128<<20)
	b.logf("text budget: %s", size(n))
	return n
}
