package main

import "fmt"

// An assignment between array pointers converted from overlapping slices
// copies the value of the right side first, like copy. Each case moves n
// bytes by d both ways and compares with copy.

type pt struct {
	x, y int64
	z    int32
	f    float64
}

var sink int

func check(name string, got, want []byte) {
	for i := range got {
		if got[i] != want[i] {
			fmt.Println(name, "differs at", i, got[i], want[i])
			sink++
			return
		}
	}
}

func fill() (x, y [256]byte) {
	for i := range x {
		x[i] = byte(i*7 + 3)
	}
	return x, x
}

func up3(b []byte, d int)     { *(*[3]byte)(b[d : d+3]) = *(*[3]byte)(b[0:3]) }
func down3(b []byte, d int)   { *(*[3]byte)(b[0:3]) = *(*[3]byte)(b[d : d+3]) }
func up5(b []byte, d int)     { *(*[5]byte)(b[d : d+5]) = *(*[5]byte)(b[0:5]) }
func down5(b []byte, d int)   { *(*[5]byte)(b[0:5]) = *(*[5]byte)(b[d : d+5]) }
func up7(b []byte, d int)     { *(*[7]byte)(b[d : d+7]) = *(*[7]byte)(b[0:7]) }
func down7(b []byte, d int)   { *(*[7]byte)(b[0:7]) = *(*[7]byte)(b[d : d+7]) }
func up12(b []byte, d int)    { *(*[12]byte)(b[d : d+12]) = *(*[12]byte)(b[0:12]) }
func down12(b []byte, d int)  { *(*[12]byte)(b[0:12]) = *(*[12]byte)(b[d : d+12]) }
func up16(b []byte, d int)    { *(*[16]byte)(b[d : d+16]) = *(*[16]byte)(b[0:16]) }
func down16(b []byte, d int)  { *(*[16]byte)(b[0:16]) = *(*[16]byte)(b[d : d+16]) }
func up24(b []byte, d int)    { *(*[24]byte)(b[d : d+24]) = *(*[24]byte)(b[0:24]) }
func down24(b []byte, d int)  { *(*[24]byte)(b[0:24]) = *(*[24]byte)(b[d : d+24]) }
func up31(b []byte, d int)    { *(*[31]byte)(b[d : d+31]) = *(*[31]byte)(b[0:31]) }
func down31(b []byte, d int)  { *(*[31]byte)(b[0:31]) = *(*[31]byte)(b[d : d+31]) }
func up32(b []byte, d int)    { *(*[32]byte)(b[d : d+32]) = *(*[32]byte)(b[0:32]) }
func down32(b []byte, d int)  { *(*[32]byte)(b[0:32]) = *(*[32]byte)(b[d : d+32]) }
func up40(b []byte, d int)    { *(*[40]byte)(b[d : d+40]) = *(*[40]byte)(b[0:40]) }
func down40(b []byte, d int)  { *(*[40]byte)(b[0:40]) = *(*[40]byte)(b[d : d+40]) }
func up64(b []byte, d int)    { *(*[64]byte)(b[d : d+64]) = *(*[64]byte)(b[0:64]) }
func down64(b []byte, d int)  { *(*[64]byte)(b[0:64]) = *(*[64]byte)(b[d : d+64]) }
func up100(b []byte, d int)   { *(*[100]byte)(b[d : d+100]) = *(*[100]byte)(b[0:100]) }
func down100(b []byte, d int) { *(*[100]byte)(b[0:100]) = *(*[100]byte)(b[d : d+100]) }

func main() {
	ds := []int{1, 2, 7, 8, 9, 15, 16, 17}
	for _, d := range ds {
		x, y := fill()
		copy(x[d:d+3], x[0:3])
		up3(y[:], d)
		check(fmt.Sprint("up 3 ", d), y[:], x[:])
		x, y = fill()
		copy(x[0:3], x[d:d+3])
		down3(y[:], d)
		check(fmt.Sprint("down 3 ", d), y[:], x[:])
	}
	for _, d := range ds {
		x, y := fill()
		copy(x[d:d+5], x[0:5])
		up5(y[:], d)
		check(fmt.Sprint("up 5 ", d), y[:], x[:])
		x, y = fill()
		copy(x[0:5], x[d:d+5])
		down5(y[:], d)
		check(fmt.Sprint("down 5 ", d), y[:], x[:])
	}
	for _, d := range ds {
		x, y := fill()
		copy(x[d:d+7], x[0:7])
		up7(y[:], d)
		check(fmt.Sprint("up 7 ", d), y[:], x[:])
		x, y = fill()
		copy(x[0:7], x[d:d+7])
		down7(y[:], d)
		check(fmt.Sprint("down 7 ", d), y[:], x[:])
	}
	for _, d := range ds {
		x, y := fill()
		copy(x[d:d+12], x[0:12])
		up12(y[:], d)
		check(fmt.Sprint("up 12 ", d), y[:], x[:])
		x, y = fill()
		copy(x[0:12], x[d:d+12])
		down12(y[:], d)
		check(fmt.Sprint("down 12 ", d), y[:], x[:])
	}
	for _, d := range ds {
		x, y := fill()
		copy(x[d:d+16], x[0:16])
		up16(y[:], d)
		check(fmt.Sprint("up 16 ", d), y[:], x[:])
		x, y = fill()
		copy(x[0:16], x[d:d+16])
		down16(y[:], d)
		check(fmt.Sprint("down 16 ", d), y[:], x[:])
	}
	for _, d := range ds {
		x, y := fill()
		copy(x[d:d+24], x[0:24])
		up24(y[:], d)
		check(fmt.Sprint("up 24 ", d), y[:], x[:])
		x, y = fill()
		copy(x[0:24], x[d:d+24])
		down24(y[:], d)
		check(fmt.Sprint("down 24 ", d), y[:], x[:])
	}
	for _, d := range ds {
		x, y := fill()
		copy(x[d:d+31], x[0:31])
		up31(y[:], d)
		check(fmt.Sprint("up 31 ", d), y[:], x[:])
		x, y = fill()
		copy(x[0:31], x[d:d+31])
		down31(y[:], d)
		check(fmt.Sprint("down 31 ", d), y[:], x[:])
	}
	for _, d := range ds {
		x, y := fill()
		copy(x[d:d+32], x[0:32])
		up32(y[:], d)
		check(fmt.Sprint("up 32 ", d), y[:], x[:])
		x, y = fill()
		copy(x[0:32], x[d:d+32])
		down32(y[:], d)
		check(fmt.Sprint("down 32 ", d), y[:], x[:])
	}
	for _, d := range ds {
		x, y := fill()
		copy(x[d:d+40], x[0:40])
		up40(y[:], d)
		check(fmt.Sprint("up 40 ", d), y[:], x[:])
		x, y = fill()
		copy(x[0:40], x[d:d+40])
		down40(y[:], d)
		check(fmt.Sprint("down 40 ", d), y[:], x[:])
	}
	for _, d := range ds {
		x, y := fill()
		copy(x[d:d+64], x[0:64])
		up64(y[:], d)
		check(fmt.Sprint("up 64 ", d), y[:], x[:])
		x, y = fill()
		copy(x[0:64], x[d:d+64])
		down64(y[:], d)
		check(fmt.Sprint("down 64 ", d), y[:], x[:])
	}
	for _, d := range ds {
		x, y := fill()
		copy(x[d:d+100], x[0:100])
		up100(y[:], d)
		check(fmt.Sprint("up 100 ", d), y[:], x[:])
		x, y = fill()
		copy(x[0:100], x[d:d+100])
		down100(y[:], d)
		check(fmt.Sprint("down 100 ", d), y[:], x[:])
	}

	// The fixed case of Go issue 54467, in one function.
	var x [64]byte
	for i := range x {
		x[i] = byte(i)
	}
	y := x
	copy(x[4:36], x[2:34])
	*(*[32]byte)(y[4:36]) = *(*[32]byte)(y[2:34])
	check("issue54467", y[:], x[:])

	// Structs: a shift by one element both ways.
	var ps, qs [6]pt
	for i := range ps {
		ps[i] = pt{int64(i), int64(-i), int32(i * 3), float64(i) / 2}
	}
	qs = ps
	copy(qs[1:5], qs[0:4])
	*(*[4]pt)(ps[1:5]) = *(*[4]pt)(ps[0:4])
	fmt.Println(ps == qs)
	copy(qs[0:4], qs[1:5])
	*(*[4]pt)(ps[0:4]) = *(*[4]pt)(ps[1:5])
	fmt.Println(ps == qs)
	fmt.Println("mismatches", sink)
}
