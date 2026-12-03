// os/exec under signals, as gc: the runtime blocks signals while it forks
// and the child sets the signals the runtime handles back to the default
// action before it runs the new program. The parent handles SIGUSR1 and
// floods its process group with it while it starts 200 children; each child
// must end, either normally or by SIGUSR1 (both are right: it depends on
// when the signal comes). Then the dispositions the new program inherits:
// a signal the parent ignores stays ignored, and one it handles has the
// default action again.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
)

func run(script string) string {
	out, err := exec.Command("/bin/sh", "-c", script).CombinedOutput()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return fmt.Sprintf("%q, killed by %v", out, ws.Signal())
		}
		return fmt.Sprintf("%q, %v", out, err)
	}
	return fmt.Sprintf("%q, %v", out, err)
}

func main() {
	// Its own process group, so that the flood reaches only this process
	// and its children.
	if err := syscall.Setpgid(0, 0); err != nil {
		panic(err)
	}
	got := make(chan os.Signal, 64)
	signal.Notify(got, syscall.SIGUSR1)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			case <-got:
			}
		}
	}()
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			syscall.Kill(0, syscall.SIGUSR1)
		}
	}()
	bad := 0
	for range 200 {
		err := exec.Command("/bin/sh", "-c", "exit 0").Run()
		if err == nil {
			continue
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() && ws.Signal() == syscall.SIGUSR1 {
				continue
			}
		}
		bad++
		if bad <= 3 {
			fmt.Println("child:", err)
		}
	}
	close(stop)
	wg.Wait()
	fmt.Println("children that ended otherwise:", bad)

	signal.Ignore(syscall.SIGINT)
	fmt.Println("ignored SIGINT:", run("kill -INT $$; echo alive"))
	signal.Notify(make(chan os.Signal, 1), syscall.SIGTERM)
	fmt.Println("handled SIGTERM:", run("kill -TERM $$; echo alive"))
}
