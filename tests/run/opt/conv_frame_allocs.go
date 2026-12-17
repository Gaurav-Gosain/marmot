// A string-to-bytes conversion whose result does not escape uses a frame
// buffer, as gc's tmpBuf, so these calls do not allocate. The buffer holds
// up to 32 bytes; longer data still goes to the heap.
package main

import (
	"fmt"
	"runtime"
)

type sink struct {
	n   int
	sum int
}

// Write reads p and keeps nothing of it.
func (s *sink) Write(p []byte) (int, error) {
	for _, c := range p {
		s.sum += int(c)
	}
	s.n += len(p)
	return len(p), nil
}

// WriteString hands Write a copy of s.
func (s *sink) WriteString(str string) (int, error) {
	return s.Write([]byte(str))
}

var counts = map[string]int{"esc": 1, "csi": 2}

func lookup(b []byte) int { return counts[string(b)] }

func same(a, b []byte) bool { return string(a) == string(b) }

// mallocs counts the heap allocations of 100 calls of f, after one call
// that may set up state on first use.
func mallocs(f func()) uint64 {
	f()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	for range 100 {
		f()
	}
	runtime.ReadMemStats(&b)
	return b.Mallocs - a.Mallocs
}

func main() {
	s := &sink{}
	key := []byte("csi")
	fmt.Println("WriteString of 3 bytes allocates:", mallocs(func() { s.WriteString("\x1b[S") }) != 0)
	fmt.Println("WriteString of 32 bytes allocates:", mallocs(func() { s.WriteString("0123456789abcdef0123456789abcdef") }) != 0)
	fmt.Println("map lookup by string(b) allocates:", mallocs(func() { _ = lookup(key) }) != 0)
	fmt.Println("string(b) compare allocates:", mallocs(func() { _ = same(key, key) }) != 0)
	fmt.Println("written:", s.n, "sum:", s.sum, "lookup:", lookup(key), "same:", same(key, []byte("csi")))
}
