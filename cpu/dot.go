package cpu

// Dot products of 32 small integers, summed into eight int32 lanes. They are
// the inner step of quantized matrix products: the caller converts the lanes
// to float and scales them. marmot expands each call to a few vector
// instructions (with AVX2: pmaddubsw or pmaddwd and one add). The Go bodies
// define the result, and gc compiles them as they are.
//
// Lane l sums the products of the elements 2l, 2l+1, 16+2l and 17+2l. This
// is the order of the instructions, and the order of the nibbles of a
// llama.cpp Q4_0 block (byte j holds elements j and j+16).

// DotU8I8 returns the lane sums of the products a[i]*b[i] of unsigned and
// signed bytes. Each sum of two adjacent products (elements 2k and 2k+1) is
// saturated to the int16 range first, as the x86 instruction pmaddubsw
// does. No pair saturates when every element of a is at most 127.
func DotU8I8(a *[32]uint8, b *[32]int8) [8]int32 {
	var r [8]int32
	for l := range 8 {
		r[l] = sat16(int32(a[2*l])*int32(b[2*l])+int32(a[2*l+1])*int32(b[2*l+1])) +
			sat16(int32(a[16+2*l])*int32(b[16+2*l])+int32(a[17+2*l])*int32(b[17+2*l]))
	}
	return r
}

// DotI8 returns the lane sums of the products a[i]*b[i] of signed bytes. The
// sums are exact.
func DotI8(a, b *[32]int8) [8]int32 {
	var r [8]int32
	for l := range 8 {
		r[l] = int32(a[2*l])*int32(b[2*l]) + int32(a[2*l+1])*int32(b[2*l+1]) +
			int32(a[16+2*l])*int32(b[16+2*l]) + int32(a[17+2*l])*int32(b[17+2*l])
	}
	return r
}

// DotU8I8Acc adds DotU8I8(a, b), converted to float32 and multiplied by
// scale, to acc. The lanes stay in vector registers between calls, where
// a loop over the [8]int32 result of DotU8I8 may not.
func DotU8I8Acc(acc *[8]float32, a *[32]uint8, b *[32]int8, scale float32) {
	p := DotU8I8(a, b)
	for l := range acc {
		acc[l] += float32(p[l]) * scale
	}
}

// DotI8Acc adds DotI8(a, b), converted to float32 and multiplied by scale,
// to acc.
func DotI8Acc(acc *[8]float32, a, b *[32]int8, scale float32) {
	p := DotI8(a, b)
	for l := range acc {
		acc[l] += float32(p[l]) * scale
	}
}

// sat16 clamps v to the int16 range.
func sat16(v int32) int32 {
	return min(max(v, -1<<15), 1<<15-1)
}
