// cgocall: calls of a one-line C function through cgo, so the time is the
// cost of the cgo call bracket. Checksum is the sum of the results.
package main

/*
static int add1(int x) { return x + 1; }
*/
import "C"

const calls = 20000000

func main() {
	s := 0
	for i := 0; i < calls; i++ {
		s += int(C.add1(C.int(i & 1023)))
	}
	println("cgocall", calls, s)
}
