// Printing of floats and complex numbers for MARMOT_WASM_SMALL=1: gc's
// fixed form up to Go 1.25 (+1.500000e+000, seven digits), which needs no
// decimal conversion tables. Without the tag, printfloat.go prints the
// shortest form, as gc does today. Pure file.
//
// Adapted from the Go project's runtime (BSD license).

//go:build marmot_small

package runtime

// printfloat64 prints v as +d.dddddde+ddd.
func printfloat64(v float64) {
	switch {
	case v != v:
		printstring("NaN")
		return
	case v+v == v && v > 0:
		printstring("+Inf")
		return
	case v+v == v && v < 0:
		printstring("-Inf")
		return
	}
	const n = 7 // digits printed
	var buf [n + 7]byte
	buf[0] = '+'
	e := 0 // exponent
	if v == 0 {
		if 1/v < 0 {
			buf[0] = '-'
		}
	} else {
		if v < 0 {
			v = -v
			buf[0] = '-'
		}
		for v >= 10 {
			e++
			v /= 10
		}
		for v < 1 {
			e--
			v *= 10
		}
		h := 5.0
		for i := 0; i < n; i++ {
			h /= 10
		}
		v += h
		if v >= 10 {
			e++
			v /= 10
		}
	}
	for i := 0; i < n; i++ {
		s := int(v)
		buf[i+2] = byte(s + '0')
		v -= float64(s)
		v *= 10
	}
	buf[1] = buf[2]
	buf[2] = '.'
	buf[n+2] = 'e'
	buf[n+3] = '+'
	if e < 0 {
		e = -e
		buf[n+3] = '-'
	}
	buf[n+4] = byte(e/100 + '0')
	buf[n+5] = byte(e/10)%10 + '0'
	buf[n+6] = byte(e%10) + '0'
	printlock()
	gwriteBytes(buf[:])
	printunlock()
}

// printfloat32 prints v as printfloat64 does.
func printfloat32(v float32) { printfloat64(float64(v)) }

// printfloat is printfloat64 (the name used by early compiler versions).
func printfloat(v float64) { printfloat64(v) }

// printcomplex128 prints c as (re im i), as gc did.
func printcomplex128(c complex128) {
	printlock()
	printstring("(")
	printfloat64(real(c))
	printfloat64(imag(c))
	printstring("i)")
	printunlock()
}

// printcomplex64 prints c as printcomplex128 does.
func printcomplex64(c complex64) { printcomplex128(complex128(c)) }

// printcomplex is printcomplex128 (the name used by early compiler versions).
func printcomplex(c complex128) { printcomplex128(c) }
