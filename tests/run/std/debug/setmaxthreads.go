// runtime/debug.SetMaxThreads: a program that needs more threads than the
// limit stops with gc's "thread exhaustion" error. Before, marmot kept the
// value and never read it. Each goroutine below blocks in a read system
// call on a pipe (a blocking descriptor, not the poller), so each one holds
// a thread, and the scheduler starts new threads for the others.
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
		fmt.Println("old limit:", debug.SetMaxThreads(10))
		var p [2]int
		if err := syscall.Pipe(p[:]); err != nil {
			fmt.Println(err)
			return
		}
		for i := 0; i < 50; i++ {
			go func() {
				var b [1]byte
				syscall.Read(p[0], b[:])
			}()
		}
		time.Sleep(10 * time.Second)
		fmt.Println("no thread exhaustion")
		return
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "MAXTHREADS_CHILD=1")
	out, err := cmd.CombinedOutput()
	s := string(out)
	code := -1
	if e, ok := err.(*exec.ExitError); ok {
		code = e.ExitCode()
	}
	fmt.Println("exit status 2:", code == 2)
	fmt.Println("old limit 10000:", strings.Contains(s, "old limit: 10000"))
	fmt.Println("limit line:", strings.Contains(s, "runtime: program exceeds 10-thread limit"))
	fmt.Println("fatal error:", strings.Contains(s, "fatal error: thread exhaustion"))
}
