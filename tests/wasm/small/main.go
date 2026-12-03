// The program of tests/wasm/small: floats in println, then a fatal panic
// with a float value.
package main

func main() {
	println(1.5, float32(0.1), complex(1, 2))
	panic(2.5)
}
