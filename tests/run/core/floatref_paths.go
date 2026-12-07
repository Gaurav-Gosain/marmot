package main

// Float aggregates over 32 bytes as parameters through every call path.
// Under MARMOT_FLOATREF they are passed by reference; the results must
// stay those of value parameters.

import "reflect"

type Mat4 struct{ m [16]float32 }

type V5 [5]float64

type C3 struct{ a, b, c complex128 }

type Mat3 [9]float32

//go:noinline
func (a Mat4) Mul(b Mat4) Mat4 {
	var r Mat4
	for c := 0; c < 4; c++ {
		for k := 0; k < 4; k++ {
			for i := 0; i < 4; i++ {
				r.m[c*4+i] += a.m[k*4+i] * b.m[c*4+k]
			}
		}
	}
	return r
}

//go:noinline
func (a Mat4) Sum() float32 {
	var s float32
	for _, v := range a.m {
		s += v
	}
	return s
}

func refMul(a, b *Mat4) Mat4 {
	var r Mat4
	for c := 0; c < 4; c++ {
		for k := 0; k < 4; k++ {
			for i := 0; i < 4; i++ {
				r.m[c*4+i] += a.m[k*4+i] * b.m[c*4+k]
			}
		}
	}
	return r
}

func refSum(a *Mat4) float32 {
	var s float32
	for _, v := range a.m {
		s += v
	}
	return s
}

type Summer interface {
	Mul(Mat4) Mat4
	Sum() float32
}

//go:noinline
func add(a, b Mat4) Mat4 { return a.Mul(b) }

var fvs = []func(Mat4, Mat4) Mat4{add}

var gfn func(Mat4) float32

var gotDefer, gotLoop float32

//go:noinline
func record(a, b Mat4) { gotDefer = a.Mul(b).Sum() }

//go:noinline
func viaDefer(a, b Mat4) float32 {
	defer record(a, b)
	a.m[0] = 999
	return 0
}

//go:noinline
func viaDeferLoop(a, b Mat4) {
	for i := 0; i < 3; i++ {
		defer func(x, y Mat4) { gotLoop += x.Mul(y).Sum() }(a, b)
	}
	a.m[0] = 999
}

//go:noinline
func send(a, b Mat4, ch chan float32) { ch <- a.Mul(b).Sum() }

//go:noinline
func mutate(x, y Mat4) float32 {
	x.m[0] = 100
	return y.m[0] + x.m[0]
}

var keep *Mat4

//go:noinline
func addr(x Mat4) float32 {
	p := &x
	p.m[1] = 50
	keep = p
	return p.Sum()
}

//go:noinline
func rec(x Mat4, n int) float32 {
	if n == 0 {
		return x.m[0]
	}
	x.m[0]++
	return rec(x, n-1) + x.m[0]
}

//go:noinline
func v5dot(x, y V5) float64 {
	var s float64
	for i := range x {
		s += x[i] * y[i]
	}
	return s
}

//go:noinline
func c3sum(x C3) complex128 { return x.a + x.b + x.c }

//go:noinline
func m3tr(x Mat3) float32 { return x[0] + x[4] + x[8] }

func gsum[T any](x T, f func(T) float32) float32 { return f(x) }

var fails int

func check(name string, got, want float64) {
	if got != want {
		fails++
		println(name, "BAD", got, want)
		return
	}
	println(name, "ok")
}

func main() {
	var a, b Mat4
	for i := range a.m {
		a.m[i] = float32(i + 1)
		b.m[i] = float32(2 * (i + 1))
	}
	want := refMul(&a, &b)
	ws := float64(refSum(&want))

	check("direct", float64(a.Mul(b).Sum()), ws)
	check("funcvalue", float64(fvs[0](a, b).Sum()), ws)
	k := float32(ws)
	gfn = func(x Mat4) float32 { return x.Sum() - k }
	check("closure", float64(gfn(a.Mul(b))), 0)
	mv := a.Mul
	check("methodvalue", float64(mv(b).Sum()), ws)
	me := Mat4.Mul
	check("methodexpr", float64(me(a, b).Sum()), ws)
	var s Summer = a
	check("iface", float64(s.Mul(b).Sum()), ws)
	check("ifacerecv", float64(s.Sum()), float64(refSum(&a)))
	var sp Summer = &a
	check("ifaceptr", float64(sp.Mul(b).Sum()), ws)
	var sl Summer = b
	check("devirt", float64(sl.Sum()), float64(refSum(&b)))

	viaDefer(a, b)
	check("defer", float64(gotDefer), ws)
	viaDeferLoop(a, b)
	check("deferloop", float64(gotLoop), 3*ws)

	ch := make(chan float32)
	a2 := a
	go send(a2, b, ch)
	a2.m[0] = 1000
	check("go", float64(<-ch), ws)

	out := reflect.ValueOf(add).Call([]reflect.Value{reflect.ValueOf(a), reflect.ValueOf(b)})
	check("reflect", float64(out[0].Interface().(Mat4).Sum()), ws)
	out = reflect.ValueOf(a).Method(0).Call([]reflect.Value{reflect.ValueOf(b)})
	check("reflectmethod", float64(out[0].Interface().(Mat4).Sum()), ws)

	check("alias", float64(mutate(a, a)), float64(a.m[0])+100)
	check("aliasafter", float64(a.m[0]), 1)
	check("addr", float64(addr(a)), float64(refSum(&a))-2+50)
	check("addrafter", float64(a.m[1]), 2)
	check("addrkeep", float64(keep.m[1]), 50)
	check("rec", float64(rec(a, 3)), 13)
	check("recafter", float64(a.m[0]), 1)
	check("generic", float64(gsum(a, Mat4.Sum)), float64(refSum(&a)))

	x := V5{1, 2, 3, 4, 5}
	y := V5{5, 4, 3, 2, 1}
	check("v5", v5dot(x, y), 35)
	c := C3{1 + 2i, 3 + 4i, 5 + 6i}
	check("c3", real(c3sum(c))+imag(c3sum(c)), 21)
	m3 := Mat3{1, 2, 3, 4, 5, 6, 7, 8, 9}
	check("mat3", float64(m3tr(m3)), 15)
	println("fails", fails)
}
