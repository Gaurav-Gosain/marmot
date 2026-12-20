// string(b) and []byte(s) whose result does not escape use a 32 byte frame buffer when the data
// fits (codegen stackconv.go, MARMOT_STACKCONV). The result must be a copy: a write to the source
// after the conversion, or to the []byte result, must not show through. A small make in a loop
// gets a fresh zeroed buffer each time.
package main

import (
	"fmt"
	"strings"
)

var sink int

//go:noinline
func fromBytes(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte('a' + i%26)
	}
	s := string(b) // a frame buffer: s does not escape
	b[0] = '#'     // must not change s
	h := 0
	for i := 0; i < len(s); i++ {
		h = h*31 + int(s[i])
	}
	return fmt.Sprint(len(s), " ", s[0] == 'a', " ", h)
}

//go:noinline
func toBytes(s string) string {
	b := []byte(s) // a frame buffer: b does not escape
	b[0] = '#'     // must not change s
	h := 0
	for _, c := range b {
		h = h*31 + int(c)
	}
	return fmt.Sprint(len(b), " ", s[0] != '#', " ", h)
}

//go:noinline
func makes(k int) int {
	t := 0
	for i := 0; i < k; i++ {
		m := make([]int, 4) // a fresh zeroed frame buffer each iteration
		t += m[i%4]
		m[i%4] = i + 1
		t += m[0] + m[1] + m[2] + m[3]
	}
	return t
}

func main() {
	for _, n := range []int{1, 5, 31, 32, 33, 100} {
		fmt.Println("fromBytes", n, fromBytes(n))
	}
	for _, n := range []int{1, 5, 32, 33, 100} {
		s := strings.Repeat("xyz", n)[:n] // built at run time, so a stray write shows
		fmt.Println("toBytes", n, toBytes(s), s[0])
	}
	fmt.Println("makes", makes(10))
	sink++
}
