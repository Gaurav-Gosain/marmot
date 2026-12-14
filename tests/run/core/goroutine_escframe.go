package main

import "fmt"

// A goroutine whose frame would hold twelve 3000-byte objects that do not
// escape. Each one fits under the per-object limit, but together they are
// more than the frames of a wasm32 goroutine can use (about 28 KiB). The
// compiler must keep the frame within the stack of the target, so the
// program prints the sums and does not overflow the stack.

type buf [3000]byte

//go:noinline
func fill(b *buf, v byte) int {
	s := 0
	for i := range b {
		b[i] = v + byte(i)
		s += int(b[i])
	}
	return s
}

//go:noinline
func frame(v byte) int {
	a, b, c, d := new(buf), new(buf), new(buf), new(buf)
	e, f, g, h := new(buf), new(buf), new(buf), new(buf)
	i, j, k, l := new(buf), new(buf), new(buf), new(buf)
	return fill(a, v) + fill(b, v+1) + fill(c, v+2) + fill(d, v+3) + fill(e, v+4) + fill(f, v+5) +
		fill(g, v+6) + fill(h, v+7) + fill(i, v+8) + fill(j, v+9) + fill(k, v+10) + fill(l, v+11)
}

func main() {
	done := make(chan int)
	for v := range 3 {
		go func() { done <- frame(byte(v)) }()
	}
	sum := 0
	for range 3 {
		sum += <-done
	}
	fmt.Println(sum, frame(9))
}
