package main

// clear during a range over a large map (several tables with
// MARMOT_MAPDIR=1): no entry that was in the map before the clear is
// produced after it, and the entries added after it may be.

import "fmt"

func main() {
	m := map[int]int{}
	for i := 0; i < 5000; i++ {
		m[i] = i
	}
	count, old := 0, 0
	cleared := false
	for k := range m {
		if cleared {
			if k < 5000 {
				old++
			}
			continue
		}
		count++
		if count == 10 {
			clear(m)
			cleared = true
			for i := 5000; i < 5003; i++ {
				m[i] = i
			}
		}
	}
	fmt.Println("old after clear:", old, "len:", len(m))
}
