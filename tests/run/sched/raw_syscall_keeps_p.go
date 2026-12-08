package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// A raw system call keeps its P, as in gc: the scheduler does not see it,
// so with one P no other goroutine runs until it returns. A forked child
// (os/exec) relies on this: its raw calls must not enter the scheduler,
// which it holds only as a copy. If RawSyscall went through the syscall
// bracket, the monitor thread would hand the P to the counting goroutine
// while the raw wait4 blocks for the 20 ms the helper process sleeps.
func main() {
	if len(os.Args) > 1 {
		time.Sleep(20 * time.Millisecond)
		return
	}
	cmd := exec.Command(os.Args[0], "sleep")
	if err := cmd.Start(); err != nil {
		fmt.Println(err)
		return
	}
	runtime.GOMAXPROCS(1)
	var n atomic.Int64
	go func() {
		for {
			n.Add(1)
			runtime.Gosched()
		}
	}()
	runtime.Gosched() // the counter runs once and waits in the run queue
	var ws syscall.WaitStatus
	before := n.Load()
	for {
		_, _, e := syscall.RawSyscall6(syscall.SYS_WAIT4, uintptr(cmd.Process.Pid), uintptr(unsafe.Pointer(&ws)), 0, 0, 0, 0)
		if e != syscall.EINTR {
			break
		}
	}
	after := n.Load()
	fmt.Println("counter ran during the raw call:", after != before, "exited:", ws.Exited())
}
