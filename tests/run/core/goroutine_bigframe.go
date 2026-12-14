// Large buffers in the frame of a goroutine. A wasm32 goroutine stack is
// 64 KiB, and its upper half is the Asyncify buffer. Frame objects of up to
// 64 KiB were kept on the stack on every target, so a 64 KiB or 16 KiB
// local buffer in a goroutine overflowed it ("goroutine stack exceeds
// 65536-byte limit"). On wasm32 such buffers now go to the heap.
package main

import "fmt"

//go:noinline
func fill(b []byte, n int) {
	for i := range b {
		b[i] = byte(i + n)
	}
}

//go:noinline
func sum(b []byte) int {
	s := 0
	for _, x := range b {
		s += int(x)
	}
	return s
}

//go:noinline
func big(n int) int {
	var a [64 << 10]byte
	fill(a[:], n)
	return sum(a[:])
}

//go:noinline
func mid(n int) int {
	var a [16 << 10]byte
	fill(a[:], n)
	return sum(a[:])
}

//go:noinline
func both(n int) int {
	var a [8 << 10]byte
	var b [8 << 10]byte
	fill(a[:], n)
	fill(b[:], n+1)
	return sum(a[:]) + sum(b[:])
}

func main() {
	done := make(chan [3]int)
	go func() { done <- [3]int{big(1), mid(2), both(3)} }()
	r := <-done
	fmt.Println(r[0], r[1], r[2])
	fmt.Println(big(4) == r[0])
}
