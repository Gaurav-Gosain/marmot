package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// A program whose only goroutine is locked to its thread and blocked
// forever is deadlocked: gc reports it. The child runs the case; the parent
// bounds it, so a hang shows as output instead of a stuck test.
func main() {
	if len(os.Args) > 1 {
		runtime.LockOSThread()
		select {}
	}
	cmd := exec.Command(os.Args[0], "child")
	var out strings.Builder
	cmd.Stderr = &out
	cmd.Start()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		first, _, _ := strings.Cut(out.String(), "\n")
		fmt.Println(first)
		fmt.Println(err)
	case <-time.After(5 * time.Second):
		cmd.Process.Kill()
		<-done
		fmt.Println("hang")
	}
}
