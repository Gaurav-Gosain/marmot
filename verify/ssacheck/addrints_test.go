package ssacheck

import "testing"

const addrSrc = `package p

import "unsafe"

var seed uint64

func direct(p *int) uint64     { return uint64(uintptr(unsafe.Pointer(p))) }
func masked(p *int) uint32     { return uint32(uintptr(unsafe.Pointer(p)) >> 3) }
func viaPhi(p *int, b bool) int {
	u := uintptr(1)
	if b {
		u = uintptr(unsafe.Pointer(p))
	}
	return int(u)
}
func stored(p *int)            { seed = uint64(uintptr(unsafe.Pointer(p))) ^ 7 }
func size(n uintptr) int       { return int(n) }
func number(x uint64) uint32   { return uint32(x) }
func keepUintptr(p *int) uintptr { return uintptr(unsafe.Pointer(p)) }
func offset(p, base *int) int32 { return int32(uintptr(unsafe.Pointer(p)) - uintptr(unsafe.Pointer(base))) }
func offsetPlus(p, base *int) int32 {
	return int32(uintptr(unsafe.Pointer(p)) - uintptr(unsafe.Pointer(base)) + uintptr(unsafe.Pointer(p)))
}
`

func TestAddrInts(t *testing.T) {
	pkg := buildSSA(t, addrSrc)
	for _, c := range []struct {
		fn  string
		n   int  // conversions to a non-uintptr integer
		bad bool // one of them carries an address
	}{
		{"direct", 1, true}, {"masked", 1, true}, {"viaPhi", 1, true}, {"stored", 1, true},
		{"size", 1, false}, {"number", 1, false}, {"keepUintptr", 0, false},
		{"offset", 1, false}, {"offsetPlus", 1, true},
	} {
		n, bad := AddrInts(pkg.Func(c.fn))
		if n != c.n || (len(bad) > 0) != c.bad {
			t.Errorf("%s: checked %d, rejected %q; want %d checked, rejected %v", c.fn, n, bad, c.n, c.bad)
		}
	}
}
