// runtime.Stack(all) of goroutines parked in runtime code: gc hides the
// runtime's park frames (gopark, its marmot variants) and shows the user
// frame first, with the wait reason in the header. goleak reads that first
// frame to find the test's main goroutine. The test polls the dump until
// each goroutine shows its wait reason, so a slow start cannot hide one.
package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:noinline
func recvWait(c chan int) { <-c }

//go:noinline
func lockWait(mu *sync.Mutex) { mu.Lock() }

//go:noinline
func selectWait(a, b chan int) {
	select {
	case <-a:
	case <-b:
	}
}

// allParked reports whether each waiting goroutine is parked with its wait
// reason.
func allParked(blocks []string) bool {
	for _, w := range [][2]string{
		{"[chan receive", "main.recvWait("},
		{"[sync.Mutex.Lock", "main.lockWait("},
		{"[select", "main.selectWait("},
	} {
		found := false
		for _, blk := range blocks {
			hdr, _, _ := strings.Cut(blk, "\n")
			if strings.Contains(hdr, w[0]) && strings.Contains(blk, w[1]) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func main() {
	c := make(chan int)
	var mu sync.Mutex
	mu.Lock()
	a, b := make(chan int), make(chan int)
	go recvWait(c)
	go lockWait(&mu)
	go selectWait(a, b)
	buf := make([]byte, 1<<16)
	var blocks []string
	deadline := time.Now().Add(10 * time.Second)
	for {
		n := runtime.Stack(buf, true)
		blocks = strings.Split(string(buf[:n]), "\n\n")
		if allParked(blocks) || !time.Now().Before(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	var out []string
	for _, blk := range blocks {
		lines := strings.Split(strings.TrimSpace(blk), "\n")
		if len(lines) < 2 {
			continue
		}
		hdr := lines[0]
		if i := strings.Index(hdr, " ["); i >= 0 {
			hdr = hdr[i:]
			if j := strings.Index(hdr, ","); j >= 0 {
				hdr = hdr[:j] + "]"
			}
		}
		top := lines[1]
		if i := strings.LastIndex(top, "("); i > 0 {
			top = top[:i]
		}
		if strings.HasPrefix(top, "main.") {
			out = append(out, hdr+" "+top)
		}
	}
	for _, s := range []string{"main.main", "main.recvWait", "main.lockWait", "main.selectWait"} {
		found := ""
		for _, o := range out {
			if strings.HasSuffix(o, " "+s) {
				found = o
			}
		}
		if found == "" {
			found = "missing " + s
		}
		fmt.Println(found)
	}
	close(c)
	mu.Unlock()
	close(a)
}
