// memcap: allocates 24 MiB in 1 MiB slices that stay live and prints a
// checksum, so the heap must hold all of it.
package main

import "fmt"

func main() {
	var keep [][]byte
	sum := 0
	for i := range 24 {
		b := make([]byte, 1<<20)
		for j := range b {
			b[j] = byte(i + j)
		}
		keep = append(keep, b)
	}
	for _, b := range keep {
		sum += int(b[len(b)-1])
	}
	fmt.Println("memcap:", len(keep), "MiB live, sum", sum)
}
