// Printing of floats and complex numbers for print, println and panic
// values: the shortest form that reads back exactly, as gc prints them
// (strconv.FormatFloat(v, 'g', -1, bitSize)), formatted by ftoa.go.
// printfloat_small.go replaces this file for MARMOT_WASM_SMALL=1. Pure file.

//go:build !marmot_small

package runtime

// printfloat64 prints v in the shortest form that reads back exactly, as
// strconv.FormatFloat(v, 'g', -1, 64) does.
func printfloat64(v float64) {
	printlock()
	gwriteBytes(appendFloat(numBuf[:0], v, 64))
	printunlock()
}

// printfloat32 prints v as strconv.FormatFloat(float64(v), 'g', -1, 32).
func printfloat32(v float32) {
	printlock()
	gwriteBytes(appendFloat(numBuf[:0], float64(v), 32))
	printunlock()
}

// printfloat is printfloat64 (the name used by early compiler versions).
func printfloat(v float64) { printfloat64(v) }

// printcomplex128 prints c as (re+imi) with shortest floats.
func printcomplex128(c complex128) {
	printlock()
	gwriteBytes(appendComplex(numBuf[:0], c, 128))
	printunlock()
}

// printcomplex64 prints c with float32 precision.
func printcomplex64(c complex64) {
	printlock()
	gwriteBytes(appendComplex(numBuf[:0], complex128(c), 64))
	printunlock()
}

// printcomplex is printcomplex128 (the name used by early compiler versions).
func printcomplex(c complex128) { printcomplex128(c) }
