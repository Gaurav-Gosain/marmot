// Package kmath computes the math functions of package gpu with integer
// operations only. Sin and Cos take the bits of a float32 and give the bits
// of the float32 that package gpu gives on the CPU: Go's portable float64
// code, rounded to float32. Each float64 operation of that code runs here as
// a software float64 operation on uint64 values, with the same operands in
// the same order and round to nearest even. So the result is the same bits
// by construction, and the exhaustive test checks every float32 input.
//
// Exp, Log, Tanh and Pow do the same for package gpu's exp, log, tanh and
// pow. No float arithmetic runs, so a device that flushes subnormal floats
// or fuses a multiply and an add gives the same bits. The kernel printers of
// internal/mgo lower this code for Metal, Vulkan and WebGPU (-gpu=exact).
//
// The code uses only what a kernel can use: uint64, uint32 and int32
// values, constants, if statements, for loops and calls of the functions of
// this file. No function has more than one result, no function calls
// itself, and no code divides or indexes. A signed integer of package gpu's
// code is a uint64 here, in two's complement.
package kmath

import _ "embed"

// Source is this file: internal/mgo lowers its functions for the kernels.
//
//go:embed kmath.go
var Source string

// The float64 constants of package gpu's sin and cos, as bits.
const (
	sin0 = 0x3de5d8fd1fd19ccd
	sin1 = 0xbe5ae5e5a9291f5d
	sin2 = 0x3ec71de3567d48a1
	sin3 = 0xbf2a01a019bfdf03
	sin4 = 0x3f8111111110f7d0
	sin5 = 0xbfc5555555555548
	cos0 = 0xbda8fa49a0861a9b
	cos1 = 0x3e21ee9d7b4e3f05
	cos2 = 0xbe927e4f7eac4bc6
	cos3 = 0x3efa01a019c844f5
	cos4 = 0xbf56c16c16c14f91
	cos5 = 0x3fa555555555554b

	pi4a      = 0x3fe921fb40000000 // 7.85398125648498535156e-1
	pi4b      = 0x3e64442d00000000 // 3.77489470793079817668e-8
	pi4c      = 0x3ce8469898cc5170 // 2.69515142907905952645e-15
	pi4       = 0x3fe921fb54442d18 // math.Pi / 4
	fourByPi  = 0x3ff45f306dc9c883 // 4 / math.Pi
	one       = 0x3ff0000000000000
	half      = 0x3fe0000000000000
	threshold = 0x41c0000000000000 // reduceThreshold, 1 << 29
	nan64     = 0x7ff8000000000001 // gpu's nan()

	signBit  = 0x8000000000000000
	fracMask = 0x000fffffffffffff
	inf64    = 0x7ff0000000000000
	two      = 0x4000000000000000
)

// The float64 constants of package gpu's exp, log, tanh and pow, as bits.
const (
	ln2Hi    = 0x3fe62e42fee00000
	ln2Lo    = 0x3dea39ef35793c76
	log2e    = 0x3ff71547652b82fe
	expOver  = 0x40862e42fefa39ef // exp's Overflow
	expUnder = 0x40874910d52d3051 // -Underflow of exp
	nearZero = 0x3e30000000000000 // exp's NearZero, 1 / (1 << 28)
	expP1    = 0x3fc5555555555555
	expP2    = 0xbf66c16c16bebd93
	expP3    = 0x3f11566aaf25de2c
	expP4    = 0xbebbbd41c5d26bf1
	expP5    = 0x3e66376972bea4d0

	logL1  = 0x3fe5555555555593
	logL2  = 0x3fd999999997fa04
	logL3  = 0x3fd2492494229359
	logL4  = 0x3fcc71c51d8e78af
	logL5  = 0x3fc7466496cb03de
	logL6  = 0x3fc39a09d078c69f
	logL7  = 0x3fc2f112df3e5244
	sqrt2h = 0x3fe6a09e667f3bcd // math.Sqrt2 / 2

	tanhMax   = 0x404601e678fc457b // 0.5 * MAXLOG
	tanhSmall = 0x3fe4000000000000 // 0.625
	tanhP0    = 0xbfeedc5baafd6f4b
	tanhP1    = 0xc058d26a0e26682d
	tanhP2    = 0xc0993ac030580563
	tanhQ0    = 0x405c33f28a581b86
	tanhQ1    = 0x40a176fa0e5535fa
	tanhQ2    = 0x40b2ec102442040c

	powBig = 0x43e0000000000000 // 1 << 63
)

// lz64 is the number of leading zero bits of x, 64 for 0.
func lz64(x uint64) uint64 {
	if x == 0 {
		return 64
	}
	n := uint64(0)
	if x>>32 == 0 {
		n += 32
		x <<= 32
	}
	if x>>48 == 0 {
		n += 16
		x <<= 16
	}
	if x>>56 == 0 {
		n += 8
		x <<= 8
	}
	if x>>60 == 0 {
		n += 4
		x <<= 4
	}
	if x>>62 == 0 {
		n += 2
		x <<= 2
	}
	if x>>63 == 0 {
		n++
	}
	return n
}

// mulHi is the high 64 bits of the 128-bit product of x and y.
func mulHi(x, y uint64) uint64 {
	const m32 = 1<<32 - 1
	x0, x1 := x&m32, x>>32
	y0, y1 := y&m32, y>>32
	w0 := x0 * y0
	t := x1*y0 + w0>>32
	w1 := t&m32 + x0*y1
	return x1*y1 + t>>32 + w1>>32
}

// round packs sign, exponent e and a 56-bit mantissa m (bit 55 set, three
// bits below the float64 mantissa) to float64 bits, round to nearest even.
// The results here are never subnormal and never overflow.
func round(sign, e, m uint64) uint64 {
	low := m & 7
	m >>= 3
	if low > 4 || low == 4 && m&1 == 1 {
		m++
		if m == 1<<53 {
			m >>= 1
			e++
		}
	}
	return sign | e<<52 | m&fracMask
}

// add is the float64 sum of a and b. a and b are 0 or normal.
func add(a, b uint64) uint64 {
	if a&^signBit == 0 {
		if b&^signBit == 0 {
			return a & b // -0 only for -0 + -0
		}
		return b
	}
	if b&^signBit == 0 {
		return a
	}
	if a&^signBit < b&^signBit {
		a, b = b, a
	}
	ea, eb := a>>52&0x7ff, b>>52&0x7ff
	ma := (a&fracMask | 1<<52) << 3
	mb := (b&fracMask | 1<<52) << 3
	d := ea - eb
	if d > 0 {
		if d > 60 {
			mb = 1
		} else {
			sticky := uint64(0)
			if mb&(1<<d-1) != 0 {
				sticky = 1
			}
			mb = mb>>d | sticky
		}
	}
	sign := a & signBit
	if (a^b)&signBit == 0 {
		m := ma + mb
		if m>>56 != 0 {
			m = m>>1 | m&1
			ea++
		}
		return round(sign, ea, m)
	}
	m := ma - mb
	if m == 0 {
		return 0
	}
	s := lz64(m) - 8
	return round(sign, ea-s, m<<s)
}

// neg is -a.
func neg(a uint64) uint64 { return a ^ signBit }

// sub is the float64 difference a - b.
func sub(a, b uint64) uint64 { return add(a, neg(b)) }

// mul is the float64 product of a and b. a and b are 0 or normal.
func mul(a, b uint64) uint64 {
	sign := (a ^ b) & signBit
	if a&^signBit == 0 || b&^signBit == 0 {
		return sign
	}
	ma := a&fracMask | 1<<52
	mb := b&fracMask | 1<<52
	e := a>>52&0x7ff + b>>52&0x7ff - 1023
	hi, lo := mulHi(ma, mb), ma*mb
	var m, sticky uint64
	if hi>>41 != 0 { // the product is at least 2^105
		m = hi<<14 | lo>>50
		sticky = lo & (1<<50 - 1)
		e++
	} else {
		m = hi<<15 | lo>>49
		sticky = lo & (1<<49 - 1)
	}
	if sticky != 0 {
		m |= 1
	}
	return round(sign, e, m)
}

// fromU64 is float64(j) for j < 2^53.
func fromU64(j uint64) uint64 {
	if j == 0 {
		return 0
	}
	e := 63 - lz64(j)
	return (e+1023)<<52 | j<<(52-e)&fracMask
}

// toU64 is uint64(a) for a float64 a in [0, 2^53).
func toU64(a uint64) uint64 {
	e := a >> 52 & 0x7ff
	if e < 1023 {
		return 0
	}
	return (a&fracMask | 1<<52) >> (1075 - e)
}

// from32 is float64(x) for the float32 bits x, x not NaN or Inf.
func from32(x uint32) uint64 {
	sign := uint64(x>>31) << 63
	e := uint64(x >> 23 & 0xff)
	m := uint64(x & 0x7fffff)
	if e == 0 {
		if m == 0 {
			return sign
		}
		s := lz64(m) - 40 // bit 23 is the implicit bit
		m <<= s
		e = 1 - s
	}
	return sign | (e+1023-127)<<52 | (m&0x7fffff)<<29
}

// to32 is the float32 bits of float32(a), round to nearest even, for a
// float64 a that is 0, normal or Inf.
func to32(a uint64) uint32 {
	sign := uint32(a >> 63 << 31)
	if a&^signBit == 0 {
		return sign
	}
	e := int32(a>>52&0x7ff) - 1023 + 127
	if e > 254 {
		return sign | 0x7f800000 // 2^128 or more: Inf
	}
	m := a&fracMask | 1<<52
	shift := uint64(29)
	if e < 1 {
		shift = uint64(29 + 1 - e)
		if shift > 54 {
			return sign
		}
		e = 0
	}
	rest := m & (1<<shift - 1)
	m >>= shift
	h := uint64(1) << (shift - 1)
	if rest > h || rest == h && m&1 == 1 {
		m++
	}
	if e == 0 {
		return sign | uint32(m) // 1 << 23 after a carry: the smallest normal
	}
	// m has its implicit bit: a carry out of the mantissa moves to the
	// exponent field.
	return sign | (uint32(e-1)<<23 + uint32(m))
}

// shl and shr are x << s and x >> s with Go's rule for s >= 64. A device
// shift uses only the low bits of s.
func shl(x, s uint64) uint64 {
	if s >= 64 {
		return 0
	}
	return x << s
}

func shr(x, s uint64) uint64 {
	if s >= 64 {
		return 0
	}
	return x >> s
}

// mPi4 is word i of the binary digits of 4/pi (package gpu's mPi4).
func mPi4(i uint64) uint64 {
	if i == 0 {
		return 0x0000000000000001
	}
	if i == 1 {
		return 0x45f306dc9c882a53
	}
	if i == 2 {
		return 0xf84eafa3ea69bb81
	}
	if i == 3 {
		return 0xb6c52b3278872083
	}
	if i == 4 {
		return 0xfca2c757bd778ac3
	}
	return 0x6e48dc74849ba5c0 // a float32 needs words 0 to 5 only
}

// reduce is one half of the product in package gpu's trigReduce for
// x >= 1 << 29: the high 64 bits for part 0, the low 64 bits for part 1.
func reduce(x, part uint64) uint64 {
	exp := x>>52&0x7ff - 1023 - 52 + 61 // exp + 61 of trigReduce, never negative here
	ix := x&fracMask | 1<<52
	digit, bitshift := exp>>6, exp&63
	z0 := shl(mPi4(digit), bitshift) | shr(mPi4(digit+1), 64-bitshift)
	z1 := shl(mPi4(digit+1), bitshift) | shr(mPi4(digit+2), 64-bitshift)
	z2 := shl(mPi4(digit+2), bitshift) | shr(mPi4(digit+3), 64-bitshift)
	z1lo := z1 * ix
	lo := z1lo + mulHi(z2, ix)
	if part == 1 {
		return lo
	}
	c := uint64(0)
	if lo < z1lo {
		c = 1
	}
	return z0*ix + mulHi(z1, ix) + c
}

// trigJ and trigZ are the results j and z of package gpu's trigReduce for
// x >= 1 << 29.
func trigJ(x uint64) uint64 {
	j := reduce(x, 0) >> 61
	if j&1 == 1 {
		j = (j + 1) & 7
	}
	return j
}

func trigZ(x uint64) uint64 {
	hi, lo := reduce(x, 0), reduce(x, 1)
	j := hi >> 61
	hi = hi<<3 | lo>>61
	lz := lz64(hi)
	e := 1023 - (lz + 1)
	hi = shl(hi, lz+1) | shr(lo, 64-(lz+1))
	hi >>= 64 - 52
	z := hi | e<<52
	if j&1 == 1 {
		z = sub(z, one)
	}
	return mul(z, pi4)
}

// smallJ and smallZ are j and z of package gpu's sin and cos for
// x < 1 << 29: j = uint64(x * (4 / Pi)), rounded up to even, and
// z = ((x - y*PI4A) - y*PI4B) - y*PI4C with y = float64(j).
func smallJ(x uint64) uint64 {
	j := toU64(mul(x, fourByPi))
	if j&1 == 1 {
		j++
	}
	return j
}

func smallZ(x uint64) uint64 {
	j := toU64(mul(x, fourByPi))
	y := fromU64(j)
	if j&1 == 1 {
		y = add(y, one)
	}
	return sub(sub(sub(x, mul(y, pi4a)), mul(y, pi4b)), mul(y, pi4c))
}

// sinPoly is z + z*zz*(...) and cosPoly 1.0 - 0.5*zz + zz*zz*(...), with
// zz = z*z, as in package gpu.
func sinPoly(z uint64) uint64 {
	zz := mul(z, z)
	p := add(mul(add(mul(add(mul(add(mul(add(mul(sin0, zz), sin1), zz), sin2), zz), sin3), zz), sin4), zz), sin5)
	return add(z, mul(mul(z, zz), p))
}

func cosPoly(z uint64) uint64 {
	zz := mul(z, z)
	p := add(mul(add(mul(add(mul(add(mul(add(mul(cos0, zz), cos1), zz), cos2), zz), cos3), zz), cos4), zz), cos5)
	return add(sub(one, mul(half, zz)), mul(mul(zz, zz), p))
}

// Sin is the float32 bits of gpu.Sin of the float32 bits x.
func Sin(x uint32) uint32 {
	if x&0x7fffffff == 0 {
		return x // ±0
	}
	if x&0x7f800000 == 0x7f800000 {
		if x&0x7fffff != 0 {
			return x | 0x400000 // NaN: sin returns x, quiet
		}
		return 0x7fc00000 // ±Inf: float32(nan())
	}
	a := from32(x & 0x7fffffff)
	var j, z uint64
	if a >= threshold {
		j, z = trigJ(a), trigZ(a)
	} else {
		j, z = smallJ(a), smallZ(a)
	}
	j &= 7
	sign := uint64(x>>31) << 63
	if j > 3 {
		sign ^= signBit
		j -= 4
	}
	var y uint64
	if j == 1 || j == 2 {
		y = cosPoly(z)
	} else {
		y = sinPoly(z)
	}
	return to32(y ^ sign)
}

// Cos is the float32 bits of gpu.Cos of the float32 bits x.
func Cos(x uint32) uint32 {
	if x&0x7f800000 == 0x7f800000 {
		return 0x7fc00000 // NaN and ±Inf: float32(nan())
	}
	a := from32(x & 0x7fffffff)
	var j, z uint64
	if a >= threshold {
		j, z = trigJ(a), trigZ(a)
	} else {
		j, z = smallJ(a), smallZ(a)
	}
	j &= 7
	sign := uint64(0)
	if j > 3 {
		j -= 4
		sign ^= signBit
	}
	if j > 1 {
		sign ^= signBit
	}
	var y uint64
	if j == 1 || j == 2 {
		y = sinPoly(z)
	} else {
		y = cosPoly(z)
	}
	return to32(y ^ sign)
}

// div is the float64 quotient a / b. a is 0 or normal, b is normal, and
// the quotient is 0 or normal.
func div(a, b uint64) uint64 {
	sign := (a ^ b) & signBit
	if a&^signBit == 0 {
		return sign
	}
	ma := a&fracMask | 1<<52
	mb := b&fracMask | 1<<52
	e := a>>52&0x7ff + 1023 - b>>52&0x7ff
	if ma < mb {
		ma <<= 1
		e--
	}
	// Long division: 55 bits of the quotient, the first one 1, and the
	// remainder for the sticky bit.
	q := uint64(0)
	for i := uint32(0); i < 55; i++ {
		q <<= 1
		if ma >= mb {
			ma -= mb
			q |= 1
		}
		ma <<= 1
	}
	if ma != 0 {
		return round(sign, e, q<<1|1)
	}
	return round(sign, e, q<<1)
}

// sqrt64 is the float64 square root of a positive float64 x that a float32
// holds (the low 29 bits of its mantissa are 0), round to nearest even.
func sqrt64(x uint64) uint64 {
	ex := x >> 52
	r := (x&fracMask | 1<<52) >> 29 // 24 bits
	if ex&1 == 1 {
		r <<= 1 // x = r * 2^(2t)
	}
	// q = floor(sqrt(r * 4^42)), digit by digit: 54 or 55 bits.
	q, rem := uint64(0), uint64(0)
	for j := uint64(0); j < 55; j++ {
		d := uint64(0)
		if j < 13 {
			d = r >> (24 - 2*j) & 3
		}
		rem = rem<<2 | d
		t := q<<2 | 1
		q <<= 1
		if rem >= t {
			rem -= t
			q |= 1
		}
	}
	sticky := uint64(0)
	if rem != 0 {
		sticky = 1
	}
	if q>>54 != 0 {
		return round(0, 54+ex>>1+458, q<<1|sticky)
	}
	return round(0, 53+ex>>1+458, q<<2|sticky)
}

// fromI is float64(k) for an integer k, |k| < 2^53.
func fromI(k uint64) uint64 {
	if k>>63 != 0 {
		return neg(fromU64(0 - k))
	}
	return fromU64(k)
}

// ldexp is package gpu's ldexp(frac, k) for a normal frac, where the
// result is normal or overflows. A result below 2^-1022 is 0 here, with
// the sign of frac: float32 rounds each such value to that 0.
func ldexp(frac, k uint64) uint64 {
	sign := frac & signBit
	e := frac>>52&0x7ff + k
	if e>>63 != 0 || e == 0 {
		return sign
	}
	if e >= 0x7ff {
		return sign | inf64
	}
	return sign | e<<52 | frac&fracMask
}

// exp64 is package gpu's exp of a float64 x that is 0 or normal, with
// ldexp's rule for results below 2^-1022.
func exp64(x uint64) uint64 {
	a := x &^ signBit
	if x>>63 == 0 && a > expOver {
		return inf64
	}
	if x>>63 != 0 && a > expUnder {
		return 0
	}
	if a < nearZero {
		return add(one, x)
	}
	t := mul(log2e, x)
	if x>>63 != 0 {
		t = sub(t, half)
	} else {
		t = add(t, half)
	}
	k := toU64(t &^ signBit)
	if t>>63 != 0 {
		k = 0 - k
	}
	fk := fromI(k)
	hi := sub(x, mul(fk, ln2Hi))
	lo := mul(fk, ln2Lo)
	// expmulti(hi, lo, k)
	r := sub(hi, lo)
	tt := mul(r, r)
	c := sub(r, mul(tt, add(expP1, mul(tt, add(expP2, mul(tt, add(expP3, mul(tt, add(expP4, mul(tt, expP5))))))))))
	y := sub(one, sub(sub(lo, div(mul(r, c), sub(two, c))), hi))
	return ldexp(y, k)
}

// log64 is package gpu's log of a positive normal float64 x.
func log64(x uint64) uint64 {
	f1 := x&fracMask | 1022<<52 // frexp
	ki := x>>52 - 1022
	if f1 < sqrt2h {
		f1 += 1 << 52 // f1 *= 2
		ki--
	}
	f := sub(f1, one)
	k := fromI(ki)
	s := div(f, add(two, f))
	s2 := mul(s, s)
	s4 := mul(s2, s2)
	t1 := mul(s2, add(logL1, mul(s4, add(logL3, mul(s4, add(logL5, mul(s4, logL7)))))))
	t2 := mul(s4, add(logL2, mul(s4, add(logL4, mul(s4, logL6)))))
	r := add(t1, t2)
	hfsq := mul(mul(half, f), f)
	return sub(mul(k, ln2Hi), sub(sub(hfsq, add(mul(s, add(hfsq, r)), mul(k, ln2Lo))), f))
}

// Exp is the float32 bits of gpu.Exp of the float32 bits x.
func Exp(x uint32) uint32 {
	if x&0x7fffffff > 0x7f800000 {
		return x | 0x400000 // NaN: exp returns x, quiet
	}
	if x == 0x7f800000 {
		return x
	}
	if x == 0xff800000 {
		return 0
	}
	return to32(exp64(from32(x)))
}

// Log is the float32 bits of gpu.Log of the float32 bits x.
func Log(x uint32) uint32 {
	if x&0x7fffffff > 0x7f800000 {
		return x | 0x400000 // NaN: log returns x, quiet
	}
	if x == 0x7f800000 {
		return x
	}
	if x&0x7fffffff == 0 {
		return 0xff800000 // -Inf
	}
	if x>>31 != 0 {
		return 0x7fc00000 // float32(nan())
	}
	return to32(log64(from32(x)))
}

// Tanh is the float32 bits of gpu.Tanh of the float32 bits x.
func Tanh(x uint32) uint32 {
	if x&0x7fffffff > 0x7f800000 {
		return x | 0x400000 // NaN: each operation returns x, quiet
	}
	if x&0x7fffffff == 0x7f800000 {
		return x&0x80000000 | 0x3f800000 // ±1
	}
	if x&0x7fffffff == 0 {
		return x // ±0
	}
	a := from32(x)
	z := a &^ signBit
	if z > tanhMax {
		return x&0x80000000 | 0x3f800000
	}
	if z >= tanhSmall {
		s := exp64(add(z, z))
		r := sub(one, div(two, add(s, one)))
		return to32(r | a&signBit)
	}
	s := mul(a, a)
	num := mul(mul(a, s), add(mul(add(mul(tanhP0, s), tanhP1), s), tanhP2))
	den := add(mul(add(mul(add(s, tanhQ0), s), tanhQ1), s), tanhQ2)
	return to32(add(a, div(num, den)))
}

// oddInt is 1 where the float32 bits y are an odd integer, else 0
// (package gpu's isOddInt).
func oddInt(y uint32) uint32 {
	e := int32(y>>23&0xff) - 127
	if e < 0 || e > 23 {
		return 0
	}
	m := y&0x7fffff | 0x800000
	s := uint32(23 - e)
	if m&(1<<s-1) != 0 {
		return 0
	}
	return m >> s & 1
}

// Pow is the float32 bits of gpu.Pow of the float32 bits x and y.
func Pow(x, y uint32) uint32 {
	ax, ay := x&0x7fffffff, y&0x7fffffff
	if ay == 0 || x == 0x3f800000 {
		return 0x3f800000
	}
	if y == 0x3f800000 {
		if ax > 0x7f800000 {
			return x | 0x400000
		}
		return x
	}
	if ax > 0x7f800000 || ay > 0x7f800000 {
		return 0x7fc00000 // float32(nan())
	}
	odd := oddInt(y)
	if ax == 0 {
		if y>>31 != 0 {
			if x>>31 != 0 && odd == 1 {
				return 0xff800000
			}
			return 0x7f800000
		}
		if x>>31 != 0 && odd == 1 {
			return x
		}
		return 0
	}
	if ay == 0x7f800000 {
		if x == 0xbf800000 {
			return 0x3f800000
		}
		if ax < 0x3f800000 {
			if y == 0x7f800000 {
				return 0
			}
			return 0x7f800000
		}
		if y == 0x7f800000 {
			return 0x7f800000
		}
		return 0
	}
	if ax == 0x7f800000 {
		if x == 0xff800000 { // pow(-0, -y)
			if y>>31 == 0 {
				if odd == 1 {
					return 0xff800000
				}
				return 0x7f800000
			}
			if odd == 1 {
				return 0x80000000
			}
			return 0
		}
		if y>>31 != 0 {
			return 0
		}
		return 0x7f800000
	}
	if y == 0x3f000000 || y == 0xbf000000 {
		if x>>31 != 0 {
			return 0x7fc00000
		}
		r := sqrt64(from32(x))
		if y == 0xbf000000 {
			r = div(one, r)
		}
		return to32(r)
	}
	xf, yf := from32(x), from32(ay) // yf = |y| first
	yi := uint64(0)                 // modf(|y|)
	ey := yf >> 52
	if ey >= 1075 {
		yi, yf = yf, 0
	} else if ey >= 1023 {
		yi = yf &^ (1<<(1075-ey) - 1)
		yf = sub(yf, yi)
	}
	if yf != 0 && x>>31 != 0 {
		return 0x7fc00000
	}
	if yi >= powBig {
		if x == 0xbf800000 {
			return 0x3f800000
		}
		if ax < 0x3f800000 {
			if y>>31 == 0 {
				return 0
			}
			return 0x7f800000
		}
		if y>>31 == 0 {
			return 0x7f800000
		}
		return 0
	}
	n := uint64(0) // int64(yi)
	if ey >= 1075 {
		n = (yi&fracMask | 1<<52) << (ey - 1075)
	} else {
		n = toU64(yi)
	}
	a1, ae := uint64(one), uint64(0)
	if yf != 0 {
		if yf > half {
			yf = sub(yf, one)
			n++
		}
		a1 = exp64(mul(yf, log64(xf)))
	}
	x1 := xf&^(0x7ff<<52) | 1022<<52 // frexp
	xe := xf>>52&0x7ff - 1022
	for i := n; i != 0; i >>= 1 {
		if xe+4096 > 8192 { // xe < -1<<12 || 1<<12 < xe
			ae += xe
			break
		}
		if i&1 == 1 {
			a1 = mul(a1, x1)
			ae += xe
		}
		x1 = mul(x1, x1)
		xe <<= 1
		if x1 < half {
			x1 = add(x1, x1)
			xe--
		}
	}
	if y>>31 != 0 {
		a1 = div(one, a1)
		ae = 0 - ae
	}
	return to32(ldexp(a1, ae))
}
