// Two threads that pass the runtime/debug.SetMaxThreads limit at the same
// time must not mix their reports: as in gc, one report prints, once, and
// the other thread stops. Before, marmot printed both, and their pieces
// interleaved ("runtime: program exceeds runtime: program exceeds 1010-...").
// The parent runs the child 20 times, because one run shows the mix only
// about 1 time in 5.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
)

func main() {
	if os.Getenv("MAXTHREADS_CHILD") == "1" {
		debug.SetMaxThreads(10)
		var p [2]int
		if err := syscall.Pipe(p[:]); err != nil {
			fmt.Println(err)
			return
		}
		for i := 0; i < 200; i++ {
			go func() {
				var b [1]byte
				syscall.Read(p[0], b[:])
			}()
		}
		time.Sleep(10 * time.Second)
		fmt.Println("no thread exhaustion")
		return
	}
	const runs = 20
	intact := 0
	for i := 0; i < runs; i++ {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "MAXTHREADS_CHILD=1")
		out, _ := cmd.CombinedOutput()
		s := string(out)
		if strings.Count(s, "runtime: program exceeds 10-thread limit\n") == 1 &&
			strings.Count(s, "program exceeds") == 1 &&
			strings.Count(s, "fatal error: thread exhaustion") == 1 {
			intact++
		} else if intact == i {
			fmt.Printf("first mixed report:\n%.300s\n", s)
		}
	}
	fmt.Printf("one intact report: %d of %d\n", intact, runs)
}
