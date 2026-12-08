// Assertions to non-empty interfaces (MARMOT_ITABCACHE: a per-site itab
// cache): one site sees more dynamic types than it has slots, types that do
// not implement the interface (cached negative results), nil sources, the
// panicking and comma-ok forms, type switches, conversions between interface
// types, a generic function, and goroutines that hit one site with different
// types at once. Each successful assertion calls a method that returns the
// value's own id, so an itab paired with the wrong type shows as a wrong id.
package main

import (
	"fmt"
	"sync"
)

type Ider interface{ ID() int }

type Namer interface {
	ID() int
	Name() string
}

type A struct{ n int }
type B struct{ n int }
type C int
type D string
type E struct{ x, y int }
type F []int
type G struct{ n int } // no methods
type H float64         // ID only

func (a A) ID() int       { return a.n }
func (a A) Name() string  { return "A" }
func (b *B) ID() int      { return b.n }
func (b *B) Name() string { return "B" }
func (c C) ID() int       { return int(c) }
func (c C) Name() string  { return "C" }
func (d D) ID() int       { return len(d) }
func (d D) Name() string  { return "D" }
func (e E) ID() int       { return e.x + e.y }
func (f F) ID() int       { return len(f) }
func (f F) Name() string  { return "F" }
func (h H) ID() int       { return int(h) }

type val struct {
	v     any
	id    int
	ider  bool
	namer bool
}

func values() []val {
	return []val{
		{A{1}, 1, true, true},
		{&B{2}, 2, true, true},
		{C(3), 3, true, true},
		{D("four"), 4, true, true},
		{E{2, 3}, 5, true, false},
		{F{1, 2, 3, 4, 5, 6}, 6, true, true},
		{G{7}, 0, false, false},
		{H(8), 8, true, false},
		{B{9}, 0, false, false}, // value B has no methods
		{9, 0, false, false},
		{"ten", 0, false, false},
		{nil, 0, false, false},
	}
}

//go:noinline
func asNamer(x any) (Namer, bool) {
	n, ok := x.(Namer)
	return n, ok
}

//go:noinline
func asIder(x any) (Ider, bool) {
	i, ok := x.(Ider)
	return i, ok
}

//go:noinline
func mustNamer(x any) (name string, err any) {
	defer func() { err = recover() }()
	return x.(Namer).Name(), nil
}

//go:noinline
func namerToIder(n Namer) Ider { return n } // conversion between interface types

//go:noinline
func iderToNamer(i Ider) (s string, err any) {
	defer func() { err = recover() }()
	return i.(Namer).Name(), nil
}

//go:noinline
func kind(x any) string {
	switch v := x.(type) {
	case nil:
		return "nil"
	case Namer:
		return "namer " + v.Name()
	case Ider:
		return fmt.Sprint("ider ", v.ID())
	case fmt.Stringer:
		return "stringer"
	default:
		return "other"
	}
}

func isNamer[T any](x any) bool {
	_, ok := x.(Namer)
	return ok
}

func main() {
	vs := values()
	// Many rounds at one site: every type comes back after the others filled
	// the slots.
	bad := 0
	hits := 0
	for r := 0; r < 1000; r++ {
		for _, v := range vs {
			n, ok := asNamer(v.v)
			if ok != v.namer || ok && n.ID() != v.id {
				bad++
			}
			i, ok := asIder(v.v)
			if ok != v.ider || ok && i.ID() != v.id {
				bad++
			}
			if ok {
				hits++
			}
		}
	}
	fmt.Println("rounds: bad", bad, "ider hits", hits)

	for _, v := range vs {
		name, err := mustNamer(v.v)
		fmt.Printf("%T: name %q err %v\n", v.v, name, err)
	}
	for _, v := range vs {
		fmt.Printf("%T: %s\n", v.v, kind(v.v))
	}
	for _, v := range vs {
		if n, ok := v.v.(Namer); ok {
			i := namerToIder(n)
			s, err := iderToNamer(i)
			fmt.Println("convert", i.ID(), s, err)
		}
	}
	var nilIder Ider
	s, err := iderToNamer(nilIder)
	fmt.Printf("nil ider: %q %v\n", s, err)
	fmt.Println("namerToIder(nil) == nil:", namerToIder(nil) == nil)
	fmt.Println("generic:", isNamer[int](A{1}), isNamer[string](A{1}), isNamer[int](G{1}), isNamer[string](nil))

	// Goroutines hit the same sites with different types at once.
	var wg sync.WaitGroup
	var mu sync.Mutex
	gbad := 0
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			mine := 0
			for r := 0; r < 20000; r++ {
				v := vs[(r*7+g*5)%len(vs)]
				n, ok := asNamer(v.v)
				if ok != v.namer || ok && n.ID() != v.id {
					mine++
				}
				i, ok := asIder(v.v)
				if ok != v.ider || ok && i.ID() != v.id {
					mine++
				}
			}
			mu.Lock()
			gbad += mine
			mu.Unlock()
		}(g)
	}
	wg.Wait()
	fmt.Println("goroutines: bad", gbad)
}
