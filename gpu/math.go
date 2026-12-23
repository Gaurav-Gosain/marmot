package gpu

import (
	"math"
	"math/bits"
)

// Math functions on float32 that a kernel may call. Each has a WGSL built
// in function of the same name. They compute in float64 with Go's portable
// math code (the code math uses where it has no assembly) and round to
// float32, so the CPU device and CUDA give the same bits. Sqrt, Abs, Floor,
// Ceil, Sin and Cos give the bits of package math. Exp, Log, Tanh and Pow
// can differ from package math in the last bit of the float64 value where
// math uses assembly, as on amd64. WebGPU, Metal and Vulkan compute them
// with the GPU's own built in functions, some of them with less precision.
// With MARMOT_GPU_EXACT=1 (Exact), Sin, Cos, Exp, Log, Tanh and Pow run
// package kmath's integer code there, which gives the bits of this code.

func Sqrt(x float32) float32  { return quiet(float32(math.Sqrt(float64(x)))) }
func Abs(x float32) float32   { return quiet(float32(math.Abs(float64(x)))) }
func Floor(x float32) float32 { return quiet(float32(floor(float64(x)))) }
func Ceil(x float32) float32  { return quiet(float32(-floor(-float64(x)))) }
func Sin(x float32) float32   { return quiet(float32(sin(float64(x)))) }
func Cos(x float32) float32   { return quiet(float32(cos(float64(x)))) }
func Exp(x float32) float32   { return quiet(float32(exp(float64(x)))) }
func Log(x float32) float32   { return quiet(float32(log(float64(x)))) }
func Tanh(x float32) float32  { return quiet(float32(tanh(float64(x)))) }
func Pow(x, y float32) float32 {
	return quiet(float32(pow(float64(x), float64(y))))
}

// quiet sets the quiet bit of a NaN result, as the float64 round trip does
// on the CPU (x86 and arm64). On the GPU the compiler can fold
// float32(float64(x)) to x, so a signaling NaN that Go's code returns as it
// is (sin and floor do) came back unquieted. NaN results of arithmetic can
// still have other payloads on the GPU (PTX gives its canonical NaN).
func quiet(x float32) float32 {
	if x != x {
		return math.Float32frombits(math.Float32bits(x) | 0x400000)
	}
	return x
}

// The functions below are Go's math/sin.go, trig_reduce.go, exp.go, log.go,
// tanh.go, pow.go, floor.go, modf.go, frexp.go and ldexp.go with the same
// operations in the same order. The coefficient tables are constants here: a
// kernel on the GPU cannot read package variables. The device version of a
// kernel takes along the functions of package gpu it calls, but not those of
// other packages, so this file calls of package math and math/bits only the
// functions that codegen turns into one instruction (TestMathDeviceCalls).

const (
	fmask  = 0x7FF
	fshift = 64 - 11 - 1
	fbias  = 1023
)

// Copyright 2009 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

const (
	sin0 = 1.58962301576546568060e-10
	sin1 = -2.50507477628578072866e-8
	sin2 = 2.75573136213857245213e-6
	sin3 = -1.98412698295895385996e-4
	sin4 = 8.33333333332211858878e-3
	sin5 = -1.66666666666666307295e-1
	cos0 = -1.13585365213876817300e-11
	cos1 = 2.08757008419747316778e-9
	cos2 = -2.75573141792967388112e-7
	cos3 = 2.48015872888517045348e-5
	cos4 = -1.38888888888730564116e-3
	cos5 = 4.16666666666665929218e-2
)

func cos(x float64) float64 {
	const (
		PI4A = 7.85398125648498535156e-1
		PI4B = 3.77489470793079817668e-8
		PI4C = 2.69515142907905952645e-15
	)
	switch {
	case isNaN(x) || isInf(x, 0):
		return nan()
	}
	sign := false
	x = math.Abs(x)
	var j uint64
	var y, z float64
	if x >= reduceThreshold {
		j, z = trigReduce(x)
	} else {
		j = uint64(x * (4 / math.Pi))
		y = float64(j)
		if j&1 == 1 {
			j++
			y++
		}
		j &= 7
		z = ((x - y*PI4A) - y*PI4B) - y*PI4C
	}
	if j > 3 {
		j -= 4
		sign = !sign
	}
	if j > 1 {
		sign = !sign
	}
	zz := z * z
	if j == 1 || j == 2 {
		y = z + z*zz*((((((sin0*zz)+sin1)*zz+sin2)*zz+sin3)*zz+sin4)*zz+sin5)
	} else {
		y = 1.0 - 0.5*zz + zz*zz*((((((cos0*zz)+cos1)*zz+cos2)*zz+cos3)*zz+cos4)*zz+cos5)
	}
	if sign {
		y = -y
	}
	return y
}

func sin(x float64) float64 {
	const (
		PI4A = 7.85398125648498535156e-1
		PI4B = 3.77489470793079817668e-8
		PI4C = 2.69515142907905952645e-15
	)
	switch {
	case x == 0 || isNaN(x):
		return x
	case isInf(x, 0):
		return nan()
	}
	sign := false
	if x < 0 {
		x = -x
		sign = true
	}
	var j uint64
	var y, z float64
	if x >= reduceThreshold {
		j, z = trigReduce(x)
	} else {
		j = uint64(x * (4 / math.Pi))
		y = float64(j)
		if j&1 == 1 {
			j++
			y++
		}
		j &= 7
		z = ((x - y*PI4A) - y*PI4B) - y*PI4C
	}
	if j > 3 {
		sign = !sign
		j -= 4
	}
	zz := z * z
	if j == 1 || j == 2 {
		y = 1.0 - 0.5*zz + zz*zz*((((((cos0*zz)+cos1)*zz+cos2)*zz+cos3)*zz+cos4)*zz+cos5)
	} else {
		y = z + z*zz*((((((sin0*zz)+sin1)*zz+sin2)*zz+sin3)*zz+sin4)*zz+sin5)
	}
	if sign {
		y = -y
	}
	return y
}

const reduceThreshold = 1 << 29

// mPi4 is word i of the binary digits of 4/pi (math's mPi4 table).
func mPi4(i uint) uint64 {
	switch i {
	case 0:
		return 0x0000000000000001
	case 1:
		return 0x45f306dc9c882a53
	case 2:
		return 0xf84eafa3ea69bb81
	case 3:
		return 0xb6c52b3278872083
	case 4:
		return 0xfca2c757bd778ac3
	case 5:
		return 0x6e48dc74849ba5c0
	case 6:
		return 0x0c925dd413a32439
	case 7:
		return 0xfc3bd63962534e7d
	case 8:
		return 0xd1046bea5d768909
	case 9:
		return 0xd338e04d68befc82
	case 10:
		return 0x7323ac7306a673e9
	case 11:
		return 0x3908bf177bf25076
	case 12:
		return 0x3ff12fffbc0b301f
	case 13:
		return 0xde5e2316b414da3e
	case 14:
		return 0xda6cfd9e4f96136e
	case 15:
		return 0x9e8c7ecd3cbfd45a
	case 16:
		return 0xea4f758fd7cbe2f6
	case 17:
		return 0x7a0e73ef14a525d4
	case 18:
		return 0xd7f6bf623f1aba10
	default:
		return 0xac06608df8f6d757
	}
}

func trigReduce(x float64) (j uint64, z float64) {
	const PI4 = math.Pi / 4
	if x < PI4 {
		return 0, x
	}
	ix := math.Float64bits(x)
	exp := int(ix>>fshift&fmask) - fbias - fshift
	ix &^= fmask << fshift
	ix |= 1 << fshift
	digit, bitshift := uint(exp+61)/64, uint(exp+61)%64
	z0 := (mPi4(digit) << bitshift) | (mPi4(digit+1) >> (64 - bitshift))
	z1 := (mPi4(digit+1) << bitshift) | (mPi4(digit+2) >> (64 - bitshift))
	z2 := (mPi4(digit+2) << bitshift) | (mPi4(digit+3) >> (64 - bitshift))
	z2hi, _ := bits.Mul64(z2, ix)
	z1hi, z1lo := bits.Mul64(z1, ix)
	z0lo := z0 * ix
	lo, c := bits.Add64(z1lo, z2hi, 0)
	hi, _ := bits.Add64(z0lo, z1hi, c)
	j = hi >> 61
	hi = hi<<3 | lo>>61
	lz := uint(bits.LeadingZeros64(hi))
	e := uint64(fbias - (lz + 1))
	hi = (hi << (lz + 1)) | (lo >> (64 - (lz + 1)))
	hi >>= 64 - fshift
	hi |= e << fshift
	z = math.Float64frombits(hi)
	if j&1 == 1 {
		j++
		j &= 7
		z--
	}
	return j, z * PI4
}

func exp(x float64) float64 {
	const (
		Ln2Hi = 6.93147180369123816490e-01
		Ln2Lo = 1.90821492927058770002e-10
		Log2e = 1.44269504088896338700e+00

		Overflow  = 7.09782712893383973096e+02
		Underflow = -7.45133219101941108420e+02
		NearZero  = 1.0 / (1 << 28)
	)
	switch {
	case isNaN(x):
		return x
	case x > Overflow:
		return inf(1)
	case x < Underflow:
		return 0
	case -NearZero < x && x < NearZero:
		return 1 + x
	}
	var k int
	switch {
	case x < 0:
		k = int(Log2e*x - 0.5)
	case x > 0:
		k = int(Log2e*x + 0.5)
	}
	hi := x - float64(k)*Ln2Hi
	lo := float64(k) * Ln2Lo
	return expmulti(hi, lo, k)
}

func expmulti(hi, lo float64, k int) float64 {
	const (
		P1 = 1.66666666666666657415e-01
		P2 = -2.77777777770155933842e-03
		P3 = 6.61375632143793436117e-05
		P4 = -1.65339022054652515390e-06
		P5 = 4.13813679705723846039e-08
	)
	r := hi - lo
	t := r * r
	c := r - t*(P1+t*(P2+t*(P3+t*(P4+t*P5))))
	y := 1 - ((lo - (r*c)/(2-c)) - hi)
	return ldexp(y, k)
}

func log(x float64) float64 {
	const (
		Ln2Hi = 6.93147180369123816490e-01
		Ln2Lo = 1.90821492927058770002e-10
		L1    = 6.666666666666735130e-01
		L2    = 3.999999999940941908e-01
		L3    = 2.857142874366239149e-01
		L4    = 2.222219843214978396e-01
		L5    = 1.818357216161805012e-01
		L6    = 1.531383769920937332e-01
		L7    = 1.479819860511658591e-01
	)
	switch {
	case isNaN(x) || isInf(x, 1):
		return x
	case x < 0:
		return nan()
	case x == 0:
		return inf(-1)
	}
	f1, ki := frexp(x)
	if f1 < math.Sqrt2/2 {
		f1 *= 2
		ki--
	}
	f := f1 - 1
	k := float64(ki)
	s := f / (2 + f)
	s2 := s * s
	s4 := s2 * s2
	t1 := s2 * (L1 + s4*(L3+s4*(L5+s4*L7)))
	t2 := s4 * (L2 + s4*(L4+s4*L6))
	R := t1 + t2
	hfsq := 0.5 * f * f
	return k*Ln2Hi - ((hfsq - (s*(hfsq+R) + k*Ln2Lo)) - f)
}

func tanh(x float64) float64 {
	const (
		MAXLOG = 8.8029691931113054295988e+01
		P0     = -9.64399179425052238628e-1
		P1     = -9.92877231001918586564e1
		P2     = -1.61468768441708447952e3
		Q0     = 1.12811678491632931402e2
		Q1     = 2.23548839060100448583e3
		Q2     = 4.84406305325125486048e3
	)
	z := math.Abs(x)
	switch {
	case z > 0.5*MAXLOG:
		if x < 0 {
			return -1
		}
		return 1
	case z >= 0.625:
		s := exp(2 * z)
		z = 1 - 2/(s+1)
		if x < 0 {
			z = -z
		}
	default:
		if x == 0 {
			return x
		}
		s := x * x
		z = x + x*s*((P0*s+P1)*s+P2)/(((s+Q0)*s+Q1)*s+Q2)
	}
	return z
}

func isOddInt(x float64) bool {
	if math.Abs(x) >= (1 << 53) {
		return false
	}
	xi, xf := modf(x)
	return xf == 0 && int64(xi)&1 == 1
}

func pow(x, y float64) float64 {
	switch {
	case y == 0 || x == 1:
		return 1
	case y == 1:
		return x
	case isNaN(x) || isNaN(y):
		return nan()
	case x == 0:
		switch {
		case y < 0:
			if signbit(x) && isOddInt(y) {
				return inf(-1)
			}
			return inf(1)
		case y > 0:
			if signbit(x) && isOddInt(y) {
				return x
			}
			return 0
		}
	case isInf(y, 0):
		switch {
		case x == -1:
			return 1
		case (math.Abs(x) < 1) == isInf(y, 1):
			return 0
		default:
			return inf(1)
		}
	case isInf(x, 0):
		if isInf(x, -1) {
			return pow(1/x, -y)
		}
		switch {
		case y < 0:
			return 0
		case y > 0:
			return inf(1)
		}
	case (y == 0.5 || y == -0.5) && x < 0:
		// math.Sqrt's NaN has the sign bit on amd64 and not on arm64.
		return nan()
	case y == 0.5:
		return math.Sqrt(x)
	case y == -0.5:
		return 1 / math.Sqrt(x)
	}
	yi, yf := modf(math.Abs(y))
	if yf != 0 && x < 0 {
		return nan()
	}
	if yi >= 1<<63 {
		switch {
		case x == -1:
			return 1
		case (math.Abs(x) < 1) == (y > 0):
			return 0
		default:
			return inf(1)
		}
	}
	a1 := 1.0
	ae := 0
	if yf != 0 {
		if yf > 0.5 {
			yf--
			yi++
		}
		a1 = exp(yf * log(x))
	}
	x1, xe := frexp(x)
	for i := int64(yi); i != 0; i >>= 1 {
		if xe < -1<<12 || 1<<12 < xe {
			ae += xe
			break
		}
		if i&1 == 1 {
			a1 *= x1
			ae += xe
		}
		x1 *= x1
		xe <<= 1
		if x1 < .5 {
			x1 += x1
			xe--
		}
	}
	if y < 0 {
		a1 = 1 / a1
		ae = -ae
	}
	return ldexp(a1, ae)
}

func isNaN(f float64) bool { return f != f }

func isInf(f float64, sign int) bool {
	return sign >= 0 && f > math.MaxFloat64 || sign <= 0 && f < -math.MaxFloat64
}

func inf(sign int) float64 {
	if sign >= 0 {
		return math.Float64frombits(0x7FF0000000000000)
	}
	return math.Float64frombits(0xFFF0000000000000)
}

func nan() float64 { return math.Float64frombits(0x7FF8000000000001) }

func signbit(x float64) bool { return math.Float64bits(x)&(1<<63) != 0 }

func floor(x float64) float64 {
	if x == 0 || isNaN(x) || isInf(x, 0) {
		return x
	}
	if x < 0 {
		d, fract := modf(-x)
		if fract != 0.0 {
			d = d + 1
		}
		return -d
	}
	d, _ := modf(x)
	return d
}

// modf is Go's portable modf: the integer part keeps the top 12+e bits.
func modf(f float64) (integer float64, frac float64) {
	if f < 1 {
		switch {
		case f < 0:
			integer, frac = modf(-f)
			return -integer, -frac
		case f == 0:
			return f, f
		}
		return 0, f
	}
	x := math.Float64bits(f)
	e := uint(x>>fshift)&fmask - fbias
	if e < 64-12 {
		x &^= 1<<(64-12-e) - 1
	}
	integer = math.Float64frombits(x)
	frac = f - integer
	return
}

func normalize(x float64) (y float64, exp int) {
	const SmallestNormal = 2.2250738585072014e-308 // 2**-1022
	if math.Abs(x) < SmallestNormal {
		return x * (1 << 52), -52
	}
	return x, 0
}

func frexp(f float64) (frac float64, exp int) {
	switch {
	case f == 0:
		return f, 0
	case isInf(f, 0) || isNaN(f):
		return f, 0
	}
	f, exp = normalize(f)
	x := math.Float64bits(f)
	exp += int((x>>fshift)&fmask) - fbias + 1
	x &^= fmask << fshift
	x |= (-1 + fbias) << fshift
	frac = math.Float64frombits(x)
	return
}

func ldexp(frac float64, exp int) float64 {
	switch {
	case frac == 0:
		return frac
	case isInf(frac, 0) || isNaN(frac):
		return frac
	}
	frac, e := normalize(frac)
	exp += e
	x := math.Float64bits(frac)
	exp += int(x>>fshift)&fmask - fbias
	if exp < -1075 {
		return math.Copysign(0, frac)
	}
	if exp > 1023 {
		if frac < 0 {
			return inf(-1)
		}
		return inf(1)
	}
	var m float64 = 1
	if exp < -1022 {
		exp += 53
		m = 1.0 / (1 << 53)
	}
	x &^= fmask << fshift
	x |= uint64(exp+fbias) << fshift
	return m * math.Float64frombits(x)
}
