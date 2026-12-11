package cpu_test

import (
	"fmt"
	"unsafe"

	"github.com/Gaurav-Gosain/marmot/cpu"
)

// Prefetch the cache line 64 elements ahead of a sum. The address may be
// past the end of the slice: a prefetch never faults. The hint does not
// change the result.
func ExamplePrefetch() {
	s := make([]int64, 1024)
	for i := range s {
		s[i] = int64(i)
	}
	base := uintptr(unsafe.Pointer(unsafe.SliceData(s)))
	var sum int64
	for i, v := range s {
		cpu.Prefetch(base+uintptr(i+64)*8, cpu.Read, 3)
		sum += v
	}
	fmt.Println(sum)
	// Output: 523776
}

// Lane l sums the products of the elements 2l, 2l+1, 16+2l and 17+2l.
func ExampleDotI8() {
	var a, b [32]int8
	for i := range 32 {
		a[i] = 1
		b[i] = int8(i - 16)
	}
	fmt.Println(cpu.DotI8(&a, &b))
	// Output: [-30 -22 -14 -6 2 10 18 26]
}

// Unsigned 4-bit weights, as a Q4_0 block holds them, times signed 8-bit
// activations.
func ExampleDotU8I8() {
	var w [32]uint8
	var x [32]int8
	for i := range 32 {
		w[i] = uint8(i % 16)
		x[i] = 2
	}
	fmt.Println(cpu.DotU8I8(&w, &x))
	// Output: [4 20 36 52 68 84 100 116]
}

// DotU8I8 saturates each sum of two adjacent products to the int16 range,
// as the x86 instruction pmaddubsw does. DotI8 is exact.
func ExampleDotU8I8_saturation() {
	var u [32]uint8
	var b, s [32]int8
	for i := range 32 {
		u[i], b[i], s[i] = 255, 127, -128
	}
	fmt.Println(cpu.DotU8I8(&u, &b)[0], cpu.DotI8(&s, &s)[0])
	// Output: 65534 65536
}

// Accumulate the scaled lane sums of two blocks in float32, as a quantized
// dot product does with the scale of each block.
func ExampleDotU8I8Acc() {
	var w [32]uint8
	var x [32]int8
	for i := range 32 {
		w[i] = uint8(i % 16)
		x[i] = 2
	}
	var acc [8]float32
	cpu.DotU8I8Acc(&acc, &w, &x, 0.5)
	cpu.DotU8I8Acc(&acc, &w, &x, 0.25)
	var sum float32
	for _, v := range acc {
		sum += v
	}
	fmt.Println(acc, sum)
	// Output: [3 15 27 39 51 63 75 87] 360
}
