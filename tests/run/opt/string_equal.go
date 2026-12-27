// Check equal-length strings next to an unreadable page. A comparison
// must not read a full word beyond a short tail.
package main

import (
	"os"
	"syscall"
	"unsafe"
)

func page() []byte {
	n := os.Getpagesize()
	b, err := syscall.Mmap(-1, 0, 2*n, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		panic(err)
	}
	if err := syscall.Mprotect(b[n:], syscall.PROT_NONE); err != nil {
		panic(err)
	}
	for i := 0; i < n; i++ {
		b[i] = byte(i)
	}
	return b[:n]
}

var calls int

func tail(b []byte, n int) string {
	calls++
	return unsafe.String(&b[len(b)-n], n)
}

func check(a, b string, equal bool) {
	if (a == b) != equal || (a != b) == equal || (a < b || a > b) == equal {
		panic("Incorrect string comparison.")
	}
}

func main() {
	a, b := page(), page()
	check("", "", true)
	check("a\x00b", "a\x00c", false)
	check("a", "a\x00", false)
	for n := 1; n <= 65; n++ {
		check(tail(a, n), tail(b, n), true)
		check(tail(a, n), tail(b, n+1), false)
	}
	check(tail(a, len(a)), tail(b, len(b)), true)
	b[len(b)-1] = 0
	check(tail(a, len(a)), tail(b, len(b)), false)
	calls = 0
	if tail(a, 1) == tail(b, 1) || calls != 2 {
		panic("Incorrect evaluation of the operands.")
	}
	println("ok")
}
