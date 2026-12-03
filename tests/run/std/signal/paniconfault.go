// runtime/debug.SetPanicOnFault turns a memory fault at a non-nil address
// into a recoverable panic whose value has an Addr method, for the calling
// goroutine only (gc keeps the flag per goroutine). Two faults: a read of a
// PROT_NONE mapping (SIGSEGV) and a read past the end of a mapped file that
// was truncated (SIGBUS, as a reader of an mmap'd file sees). Before, the
// flag was a global that the fault handler never read: both died with
// "unexpected fault address".
package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"syscall"
	"unsafe"
)

func read(b []byte, i int) (v byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(error)
			if !ok {
				panic(r)
			}
			err = e
		}
	}()
	return b[i], nil
}

func describe(err error, base []byte) string {
	if err == nil {
		return "no fault"
	}
	_, isRT := err.(runtime.Error)
	a, hasAddr := err.(interface{ Addr() uintptr })
	inside := false
	if hasAddr {
		lo := uintptr(0)
		if len(base) > 0 {
			lo = uintptr(unsafeAddr(base))
		}
		inside = a.Addr() >= lo && a.Addr() < lo+uintptr(cap(base))
	}
	return fmt.Sprintf("runtime.Error %v, Addr %v, address in the mapping %v, message %q", isRT, hasAddr, inside, err.Error())
}

func unsafeAddr(b []byte) unsafe.Pointer { return unsafe.Pointer(unsafe.SliceData(b)) }

func main() {
	old := debug.SetPanicOnFault(true)
	fmt.Println("old setting:", old)

	page := os.Getpagesize()
	none, err := syscall.Mmap(-1, 0, page, syscall.PROT_NONE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		fmt.Println("mmap:", err)
		return
	}
	_, err = read(none, 8)
	fmt.Println("PROT_NONE read:", describe(err, none))

	f, err := os.CreateTemp("", "paniconfault")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer os.Remove(f.Name())
	f.Write(make([]byte, 2*page))
	m, err := syscall.Mmap(int(f.Fd()), 0, 2*page, syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		fmt.Println("mmap file:", err)
		return
	}
	v, err := read(m, page+1)
	fmt.Println("read before truncate:", v, err)
	f.Truncate(0)
	_, err = read(m, page+1)
	fmt.Println("read after truncate:", describe(err, m))

	// The setting belongs to the goroutine that made it.
	done := make(chan bool)
	go func() { done <- debug.SetPanicOnFault(false) }()
	fmt.Println("new goroutine's old setting:", <-done)
	fmt.Println("this goroutine's setting:", debug.SetPanicOnFault(false))
}
