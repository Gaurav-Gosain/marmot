// Command pipe writes 16 MiB of UTF-8 text to standard output (letters, 2-,
// 3- and 4-byte runes and newlines), in writes of sizes from 1 byte to 1 MiB
// that split runes, as a stream that reader.mjs can recompute. A write
// error ends it with status 3 and the error on standard error.
package main

import (
	"fmt"
	"os"
)

func main() {
	b := stream()
	sizes := []int{1, 100, 4096, 65536, 1 << 20, 333333}
	for off, k := 0, 0; off < len(b); k++ {
		n := min(sizes[k%len(sizes)], len(b)-off)
		if _, err := os.Stdout.Write(b[off : off+n]); err != nil {
			fmt.Fprintln(os.Stderr, "write:", err)
			os.Exit(3)
		}
		off += n
	}
}

// stream is the text: runes chosen by a linear congruential generator until
// it holds at least 16 MiB.
func stream() []byte {
	const total = 16 << 20
	runes := []string{"é", "€", "😀", "\n"}
	b := make([]byte, 0, total+4)
	x := uint32(1)
	for len(b) < total {
		x = x*1664525 + 1013904223
		if k := x >> 27; k < 26 {
			b = append(b, byte('a'+k))
		} else {
			b = append(b, runes[(k-26)%4]...)
		}
	}
	return b
}
