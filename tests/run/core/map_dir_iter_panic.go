// A range that panics out of its loop (recovered) never reaches its end, so
// with MARMOT_MAPDIR=1 its count stays open and the map stops reusing retired
// arrays. That costs memory only: the map must still grow, find every key and
// range over every entry, also after many such panics and with panics while
// it grows.
package main

import "fmt"

func panicRange(m map[int]int) (seen int) {
	defer func() { recover() }()
	for range m {
		seen++
		panic("out")
	}
	return
}

func check(m map[int]int, n int) (bad, missing int) {
	c := 0
	for k, v := range m {
		c++
		if v != k*3 {
			bad++
		}
	}
	for i := 0; i < n; i++ {
		if v, ok := m[i]; !ok || v != i*3 {
			missing++
		}
	}
	return bad + c - len(m), missing
}

func main() {
	m := map[int]int{}
	for i := 0; i < 5000; i++ {
		m[i] = i * 3
	}
	for j := 0; j < 1000; j++ {
		panicRange(m)
	}
	for i := 5000; i < 200000; i++ {
		m[i] = i * 3
		if i%3000 == 0 {
			panicRange(m)
		}
	}
	bad, missing := check(m, 200000)
	fmt.Println("panics then grown:", len(m), "bad", bad, "missing", missing)
	for i := 0; i < 200000; i += 2 {
		delete(m, i)
	}
	for i := 200000; i < 400000; i += 2 {
		m[i+1] = (i + 1) * 3
		if i%5000 == 0 {
			panicRange(m)
		}
	}
	c := 0
	for k, v := range m {
		if k%2 == 1 && v == k*3 {
			c++
		}
	}
	fmt.Println("deleted and regrown:", len(m), c == len(m))
}
