// cgo: small integers cross the C boundary extended to 32 bits in both
// directions (Apple arm64 has the callee extend results and the caller
// extend arguments), with -1, 255 and the 16-bit limits.
package main

/*
#include <stdint.h>
#include <stdbool.h>
extern int8_t goI8(int8_t);
extern uint8_t goU8(uint8_t);
extern int16_t goI16(int16_t);
extern uint16_t goU16(uint16_t);
extern bool goNot(bool);
static __attribute__((noinline)) int8_t cI8(int8_t x) { return x; }
static __attribute__((noinline)) uint8_t cU8(uint8_t x) { return x; }
static __attribute__((noinline)) int16_t cI16(int16_t x) { return x; }
static __attribute__((noinline)) uint16_t cU16(uint16_t x) { return x; }
static __attribute__((noinline)) int cWideI8(int8_t x) { return x; }
static __attribute__((noinline)) int cWideU8(uint8_t x) { return x; }
static __attribute__((noinline)) int cWideI16(int16_t x) { return x; }
static __attribute__((noinline)) int cWideU16(uint16_t x) { return x; }
static __attribute__((noinline)) int cNeg8(int v) { return (int8_t)v; }
static long long fromGo(void) {
	long long s = 0;
	s = s * 1000 + goI8(-1);
	s = s * 1000 + goU8(255);
	s = s * 100000 + goI16(-32768);
	s = s * 100000 + goU16(65535);
	return s;
}
static int fromGoEach(int k) {
	switch (k) {
	case 0: return goI8(-1);
	case 1: return goU8(255);
	case 2: return goI8(-128);
	case 3: return goI16(-1);
	case 4: return goU16(65535);
	case 5: return goI16(-32768);
	case 6: return goNot(false) + 10 * goNot(true);
	}
	return 0;
}
*/
import "C"

import "fmt"

//export goI8
func goI8(x C.int8_t) C.int8_t { return x }

//export goU8
func goU8(x C.uint8_t) C.uint8_t { return x }

//export goI16
func goI16(x C.int16_t) C.int16_t { return x }

//export goU16
func goU16(x C.uint16_t) C.uint16_t { return x }

//export goNot
func goNot(b C.bool) C.bool { return !b }

//go:noinline
func neg(x int) int8 { return int8(x) }

func main() {
	// Go to C: arguments the callee reads as int, results Go reads.
	fmt.Println(C.cWideI8(C.int8_t(neg(-1))), C.cWideU8(C.uint8_t(neg(-1))), C.cWideI16(-32768), C.cWideU16(65535))
	fmt.Println(int(C.cI8(-1)), int(C.cU8(255)), int(C.cI16(-1)), int(C.cU16(65535)), int(C.cI8(C.int8_t(C.cNeg8(255)))))
	var s int
	for _, v := range []int8{-1, -128, 127} {
		s = s*1000 + int(C.cI8(C.int8_t(v)))
	}
	fmt.Println(s)
	// C to Go: arguments Go reads, results C reads as int.
	fmt.Println(int64(C.fromGo()))
	for k := 0; k < 7; k++ {
		fmt.Print(int(C.fromGoEach(C.int(k))), " ")
	}
	fmt.Println()
}
