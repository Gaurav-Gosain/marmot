package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// Each child process starts a grandchild with one P, so a system call
// that takes longer than the monitor's tick loses the P (no P is idle).
// A heap of 32 MB makes each fork copy page tables for a while. The first
// Start of a process forks for the CLONE_PIDFD probe, the second for the
// grandchild. A forked child whose raw system calls (the clone, dup2,
// execve, exit_group) went through the scheduler could wait forever for a
// P, and its parent with it. A child that does not finish in time counts
// as hung. raw_syscall_keeps_p checks the same rule deterministically.
func main() {
	if len(os.Args) > 1 {
		if os.Args[1] == "leaf" {
			return
		}
		ballast := make([]byte, 32<<20)
		for i := 0; i < len(ballast); i += 4096 {
			ballast[i] = 1
		}
		runtime.GOMAXPROCS(1)
		err := exec.Command(os.Args[0], "leaf").Run()
		runtime.KeepAlive(ballast)
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		return
	}
	var wg sync.WaitGroup
	var hung, failed atomic.Int32
	sem := make(chan struct{}, 2)
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			cmd := exec.Command(os.Args[0], "child")
			if err := cmd.Start(); err != nil {
				failed.Add(1)
				return
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case err := <-done:
				if err != nil {
					failed.Add(1)
				}
			case <-time.After(5 * time.Second):
				hung.Add(1)
				cmd.Process.Kill()
				<-done
			}
		}()
	}
	wg.Wait()
	fmt.Println("hung", hung.Load(), "failed", failed.Load())
}
