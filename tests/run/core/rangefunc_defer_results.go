// The return expressions run before the defers. The result loads run after them.
package main

func iter(yield func(int) bool) {
	for i := 1; i <= 3; i++ {
		if !yield(i) {
			return
		}
	}
}

//go:noinline
func exits(mode int) (a, b int) {
	for i := range iter {
		defer func(v int) {
			a = a*10 + v
			b += v
		}(i)
		if i == 2 {
			switch mode {
			case 1:
				continue
			case 2:
				goto done
			case 3:
				return 4, 5
			}
			if mode == 4 {
				break
			}
		}
		b++
	}
	a = 7
done:
	return
}

//go:noinline
func nested[T ~int](base T) (r T) {
	for i := range iter {
		for j := range iter {
			defer func() { r = r*10 + T(i+j) }()
		}
	}
	return base
}

//go:noinline
func recovered() (r int) {
	for i := range iter {
		defer func() {
			if recover() != nil {
				r = 10
			}
			r += i
		}()
		if i == 2 {
			panic("stop")
		}
	}
	return -1
}

//go:noinline
func unnamed(p *int) int {
	for i := range iter {
		defer func() { *p += i }()
	}
	return *p
}

//go:noinline
func mixed(p *int) (a, b int) {
	for i := range iter {
		defer func() {
			a += *p
			*p += i
		}()
	}
	return 1, *p
}

func main() {
	for mode := range 5 {
		a, b := exits(mode)
		println(a, b)
	}
	println(nested(1))
	println(recovered())
	x := 5
	println(unnamed(&x), x)
	a, b := mixed(&x)
	println(a, b, x)
}
