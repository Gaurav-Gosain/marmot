package main

// == and != on arrays longer than 64 elements that are not big values
// (at most 256 bytes), the shape of regexp2's dispatchTablesEqual: these
// failed with M0025 before.

type table struct {
	ASCII *[128]uint16
}

func tablesEqual(left, right []table) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i].ASCII != nil && *left[i].ASCII != *right[i].ASCII {
			return false
		}
	}
	return true
}

type inner struct {
	a [100]int8
	b int
}

func main() {
	var x, y [128]uint16
	for i := range x {
		x[i], y[i] = uint16(i*3), uint16(i*3)
	}
	l := []table{{&x}, {nil}}
	r := []table{{&y}, {nil}}
	println(tablesEqual(l, r))
	y[127]++
	println(tablesEqual(l, r), x == y, x != y)

	var b1, b2 [65]byte
	println(b1 == b2)
	b2[64] = 1
	println(b1 == b2, b1 != b2)

	var zero float64
	var f1, f2 [100]float64
	f2[50] = -zero
	println(f1 == f2)
	f1[3], f2[3] = zero/zero, zero/zero
	println(f1 == f2, f1 != f2)

	var s1, s2 [70]string
	s1[69], s2[69] = "go", "g"+"o"
	println(s1 == s2)
	s2[0] = "x"
	println(s1 == s2)

	var n1, n2 [2][65]int32
	n2[1][64] = 7
	println(n1 == n2, n1[0] == n2[0])

	var i1, i2 inner
	println(i1 == i2)
	i2.a[99] = -1
	println(i1 == i2, any(i1) == any(i2), any(x) == any(x))
}
