// GODEBUG=gctrace=1 prints a line per collection to standard error in
// gc's format. Before, marmot ignored the setting (it had only its own
// MARMOT_GCTRACE format). The child forces two collections, the second with
// 64 MiB live, and allocates enough for collections of its own.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

var keep []byte
var sink []byte

var line = regexp.MustCompile(`^gc (\d+) @(\d+\.\d{3})s (\d+)%: [0-9.]+\+[0-9.]+\+[0-9.]+ ms clock, [0-9.]+\+[0-9.]+/[0-9.]+/[0-9.]+\+[0-9.]+ ms cpu, (\d+)->(\d+)->(\d+) MB, (\d+) MB goal, \d+ MB stacks, \d+ MB globals, (\d+) P( \(forced\))?$`)

func main() {
	if os.Getenv("GCTRACE_CHILD") == "1" {
		runtime.GC()
		keep = make([]byte, 64<<20)
		for i := range keep {
			keep[i] = 1
		}
		runtime.GC()
		for i := 0; i < 400; i++ {
			sink = make([]byte, 1<<20)
		}
		fmt.Println("done")
		return
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "GCTRACE_CHILD=1", "GODEBUG=gctrace=1", "GOGC=100", "GOMAXPROCS=2")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	fmt.Printf("child: %s", out)
	if err != nil {
		fmt.Println(err)
	}
	var n, forced, bad, auto int
	ordered, procs := true, true
	last := 0
	secondForcedLive := -1
	for _, l := range strings.Split(strings.TrimSpace(stderr.String()), "\n") {
		m := line.FindStringSubmatch(l)
		if m == nil {
			bad++
			fmt.Printf("not in gc's format: %q\n", l)
			continue
		}
		n++
		num, _ := strconv.Atoi(m[1])
		if num != last+1 {
			ordered = false
		}
		last = num
		if m[8] != "2" {
			procs = false
		}
		if m[9] != "" {
			forced++
			if forced == 2 {
				secondForcedLive, _ = strconv.Atoi(m[6])
			}
		} else {
			auto++
		}
	}
	fmt.Println("lines in gc's format:", n > 0 && bad == 0)
	fmt.Println("numbered 1, 2, ...:", ordered)
	fmt.Println("forced collections: ", forced)
	fmt.Println("collections of its own:", auto > 0)
	fmt.Println("64 MB live after the second forced collection:", secondForcedLive == 64)
	fmt.Println("2 P:", procs)
}
