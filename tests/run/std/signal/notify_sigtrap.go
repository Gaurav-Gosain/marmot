// With asynchronous preemption (MARMOT_ASYNCPREEMPT=1) on arm64, the
// preemption stub ends in a brk, so the runtime's SIGTRAP handler must stay
// installed. Before, signal.Notify(SIGTRAP) replaced it with the queueing
// handler: the next preemption trapped again forever. signal.Stop and
// signal.Ignore put SIG_DFL and SIG_IGN in its place: the next preemption
// killed the process. A SIGTRAP sent with kill still reaches Notify, and
// Ignore drops it, as in gc. A switch from Notify to Ignore while traps
// arrive must not kill the process. On other targets nothing traps and the
// program passes the same way. A SIGTRAP ignored at startup is in the core
// test sigtrap_owned only: gc does not keep that SIG_IGN, so a sent trap
// kills a gc program there and the golden cannot hold the case.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
)

var stop atomic.Bool

func spinner(rounds *atomic.Int64) {
	x := uint64(1)
	for !stop.Load() {
		for i := 0; i < 1000; i++ {
			x = x*6364136223846793005 + 1442695040888963407
		}
		if x != 0 {
			rounds.Add(1)
		}
	}
}

// preempt runs a spinner on the only P, then sleeps: the main goroutine
// comes back only when sysmon preempts the spinner.
func preempt(what string) {
	stop.Store(false)
	var rounds atomic.Int64
	go spinner(&rounds)
	start := time.Now()
	time.Sleep(50 * time.Millisecond)
	stop.Store(true)
	fmt.Printf("%s: main back %v, spinner ran %v\n", what, time.Since(start) < 5*time.Second, rounds.Load() > 0)
	time.Sleep(10 * time.Millisecond) // the spinner sees stop and ends
}

func sequence() {
	runtime.GOMAXPROCS(1)
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGTRAP)
	preempt("notify")
	select {
	case s := <-c:
		fmt.Println("unexpected signal before kill:", s)
	default:
	}
	syscall.Kill(os.Getpid(), syscall.SIGTRAP)
	select {
	case s := <-c:
		fmt.Println("kill reached notify:", s == syscall.SIGTRAP)
	case <-time.After(5 * time.Second):
		fmt.Println("kill did not reach notify")
	}
	signal.Stop(c)
	preempt("stop")
	signal.Ignore(syscall.SIGTRAP)
	syscall.Kill(os.Getpid(), syscall.SIGTRAP)
	time.Sleep(20 * time.Millisecond)
	preempt("ignore")
}

// Notify to Ignore and back while another goroutine sends traps.
func race() {
	runtime.GOMAXPROCS(2)
	signal.Ignore(syscall.SIGTRAP) // the first trap must not find the default action
	var done atomic.Bool
	finished := make(chan bool)
	go func() {
		for !done.Load() {
			syscall.Kill(os.Getpid(), syscall.SIGTRAP)
		}
		finished <- true
	}()
	c := make(chan os.Signal, 1)
	for i := 0; i < 2000; i++ {
		signal.Notify(c, syscall.SIGTRAP)
		signal.Ignore(syscall.SIGTRAP)
	}
	done.Store(true)
	<-finished
	fmt.Println("race: survived")
}

func main() {
	switch os.Getenv("NOTIFY_SIGTRAP_CHILD") {
	case "sequence":
		sequence()
		return
	case "race":
		race()
		return
	}
	check := func(mode string, runs int, want string) {
		bad := 0
		for i := 0; i < runs; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			cmd := exec.CommandContext(ctx, os.Args[0])
			cmd.Env = append(os.Environ(), "NOTIFY_SIGTRAP_CHILD="+mode, "MARMOT_ASYNCPREEMPT=1", "GOMAXPROCS=1")
			out, err := cmd.CombinedOutput()
			hung := ctx.Err() == context.DeadlineExceeded
			cancel()
			if got := fmt.Sprintf("%s%v\n", out, err); got != want {
				bad++
				if bad == 1 {
					fmt.Printf("%s run %d:\n%s", mode, i, got)
				}
				if hung {
					break // a hung child takes the whole timeout
				}
			}
		}
		fmt.Printf("%s: %d of %d runs wrong\n", mode, bad, runs)
	}
	check("sequence", 5, "notify: main back true, spinner ran true\nkill reached notify: true\nstop: main back true, spinner ran true\nignore: main back true, spinner ran true\n<nil>\n")
	check("race", 3, "race: survived\n<nil>\n")
}
