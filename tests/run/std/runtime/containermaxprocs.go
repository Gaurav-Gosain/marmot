// The default GOMAXPROCS follows the CPU limit of the process's cgroup, as
// in gc 1.25: the CPU count, lowered to the limit rounded up (at least 2).
// GODEBUG=containermaxprocs=0 turns it off; a GOMAXPROCS variable or call
// overrides it until runtime.SetDefaultGOMAXPROCS. Before, marmot used the
// CPU count only, and had no SetDefaultGOMAXPROCS.
//
// With MAXPROCS_WAIT=N the program waits up to 10 s for GOMAXPROCS to
// become N (a check job changes the limit of a systemd unit meanwhile).
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// cgroupLimit reads the CPU limit of the leaf cgroup v2 (quota/period
// rounded up), or 0 for none.
func cgroupLimit() int {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return 0
	}
	var path string
	for _, l := range strings.Split(string(b), "\n") {
		if p, ok := strings.CutPrefix(l, "0::"); ok {
			path = p
		}
	}
	if path == "" {
		return 0
	}
	m, err := os.ReadFile("/sys/fs/cgroup" + path + "/cpu.max")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(m))
	if len(f) != 2 || f[0] == "max" {
		return 0
	}
	q, _ := strconv.Atoi(f[0])
	p, _ := strconv.Atoi(f[1])
	if q <= 0 || p <= 0 {
		return 0
	}
	return (q + p - 1) / p
}

func want() int {
	n := runtime.NumCPU()
	if l := cgroupLimit(); l > 0 {
		n = min(n, max(l, 2))
	}
	return n
}

func child(env ...string) string {
	cmd := exec.Command(os.Args[0], "child")
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Sprint(err, ": ", string(out))
	}
	return strings.TrimSpace(string(out))
}

func main() {
	if w := os.Getenv("MAXPROCS_WAIT"); w != "" {
		n, _ := strconv.Atoi(w)
		fmt.Println("GOMAXPROCS at start:", runtime.GOMAXPROCS(0))
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if runtime.GOMAXPROCS(0) == n {
				fmt.Println("GOMAXPROCS became", n)
				return
			}
		}
		fmt.Println("GOMAXPROCS stayed", runtime.GOMAXPROCS(0), "want", n)
		return
	}
	if os.Getenv("GOMAXPROCS") != "" && len(os.Args) == 1 && os.Getenv("MAXPROCS_CLEAN") == "" {
		// The checks below are for the default: run again without the
		// variable (a test runner may set it).
		var env []string
		for _, e := range os.Environ() {
			if !strings.HasPrefix(e, "GOMAXPROCS=") {
				env = append(env, e)
			}
		}
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(env, "MAXPROCS_CLEAN=1")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Println(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "child" {
		g := runtime.GOMAXPROCS(0)
		if os.Getenv("GOMAXPROCS") == "" {
			fmt.Println("the CPU count", g == runtime.NumCPU())
			return
		}
		runtime.SetDefaultGOMAXPROCS()
		fmt.Println("from the variable", g, "then after SetDefaultGOMAXPROCS the default", runtime.GOMAXPROCS(0) == want())
		return
	}
	fmt.Println("GOMAXPROCS is the default:", runtime.GOMAXPROCS(0) == want())
	old := runtime.GOMAXPROCS(1)
	fmt.Println("GOMAXPROCS(1) returns the default:", old == want())
	runtime.SetDefaultGOMAXPROCS()
	fmt.Println("after SetDefaultGOMAXPROCS:", runtime.GOMAXPROCS(0) == want())
	fmt.Println("GODEBUG=containermaxprocs=0:", child("GODEBUG=containermaxprocs=0"))
	fmt.Println("GOMAXPROCS=3:", child("GOMAXPROCS=3"))
}
