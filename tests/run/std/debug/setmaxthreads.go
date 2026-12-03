// runtime/debug.SetMaxThreads: a program that needs more threads than the
// limit stops with gc's "thread exhaustion" error. Before, marmot kept the
// value and never read it. Each goroutine below locks its thread and
// blocks, so every one needs its own thread.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
)

func main() {
	if os.Getenv("MAXTHREADS_CHILD") == "1" {
		fmt.Println("old limit:", debug.SetMaxThreads(10))
		block := make(chan bool)
		for i := 0; i < 50; i++ {
			go func() {
				runtime.LockOSThread()
				<-block
			}()
		}
		for i := 0; i < 1000; i++ {
			runtime.Gosched()
		}
		select {}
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
