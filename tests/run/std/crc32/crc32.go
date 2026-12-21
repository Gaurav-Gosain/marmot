// Checks hash/crc32 for the IEEE and Castagnoli tables (the runtime kernels)
// and Koopman (the generic code) over every alignment and the lengths around
// the 16- and 64-byte fold steps, in one call and split in two.
package main

import (
	"fmt"
	"hash/crc32"
)

func main() {
	buf := make([]byte, 9000)
	x := uint32(2463534242)
	for i := range buf {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		buf[i] = byte(x)
	}
	tabs := []struct {
		name string
		t    *crc32.Table
	}{
		{"ieee", crc32.IEEETable},
		{"castagnoli", crc32.MakeTable(crc32.Castagnoli)},
		{"koopman", crc32.MakeTable(crc32.Koopman)},
	}
	fmt.Printf("check %08x %08x\n", crc32.ChecksumIEEE([]byte("123456789")), crc32.Checksum([]byte("123456789"), tabs[1].t))
	for _, tb := range tabs {
		var sum, bad uint32
		n := 0
		for off := 0; off < 16; off++ {
			for ln := 0; ln < 600; ln++ {
				p := buf[off : off+ln]
				a := crc32.Update(7, tb.t, p)
				b := crc32.Update(crc32.Update(7, tb.t, p[:ln/3]), tb.t, p[ln/3:])
				if a != b {
					bad++
				}
				sum = sum*31 + a
				n++
			}
		}
		for _, ln := range []int{1024, 1500, 4096, 4097, 8191, 8999} {
			h := crc32.New(tb.t)
			h.Write(buf[:ln])
			fmt.Printf("%s %d %08x\n", tb.name, ln, h.Sum32())
		}
		fmt.Printf("%s: %d sums %08x, %d split mismatches\n", tb.name, n, sum, bad)
	}
}
