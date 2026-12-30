// runtime.entersyscallblock hands the P off before a system call that waits.
// With one P and a call that only another goroutine can end, exitsyscall
// must then get a P back, thousands of times.
package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

//go:linkname entersyscallblock runtime.entersyscallblock
func entersyscallblock()

//go:linkname exitsyscall runtime.exitsyscall
func exitsyscall()

//go:nosplit
func blockingRead(fd, buf uintptr) uintptr {
	entersyscallblock()
	n, _, _ := syscall.RawSyscall(syscall.SYS_READ, fd, buf, 1)
	exitsyscall()
	return n
}

var buf [1]byte

func main() {
	runtime.GOMAXPROCS(1)
	var p [2]int
	if err := syscall.Pipe(p[:]); err != nil {
		panic(err)
	}
	const rounds = 5000
	turn := make(chan bool)
	go func() {
		for range rounds {
			<-turn
			syscall.Write(p[1], []byte{'x'})
		}
	}()
	got := uintptr(0)
	for range rounds {
		turn <- true
		got += blockingRead(uintptr(p[0]), uintptr(unsafe.Pointer(&buf[0])))
	}
	fmt.Println(got)
}
