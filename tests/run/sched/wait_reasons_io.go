// A goroutine that waits to read a pipe shows "IO wait" in a goroutine
// dump, as gc names it. It sleeps first, so a park that names no reason
// would show the stale "sleep".
package main

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"time"
)

func gid() int {
	b := make([]byte, 64)
	b = b[:runtime.Stack(b, false)]
	b = bytes.TrimPrefix(b, []byte("goroutine "))
	n, _ := strconv.Atoi(string(b[:bytes.IndexByte(b, ' ')]))
	return n
}

// state is the state of goroutine id in a dump of all goroutines.
func state(id int) string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	prefix := []byte("goroutine " + strconv.Itoa(id) + " [")
	for _, line := range bytes.Split(buf, []byte("\n")) {
		if bytes.HasPrefix(line, prefix) {
			rest := line[len(prefix):]
			if end := bytes.LastIndexByte(rest, ']'); end >= 0 {
				return string(rest[:end])
			}
		}
	}
	return ""
}

func main() {
	r, w, err := os.Pipe()
	if err != nil {
		panic(err)
	}
	defer w.Close()
	ids := make(chan int)
	go func() {
		ids <- gid()
		time.Sleep(time.Millisecond)
		r.Read(make([]byte, 1))
	}()
	id := <-ids
	st := ""
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if st = state(id); st == "IO wait" {
			break
		}
	}
	fmt.Printf("pipe read: %s\n", st)
}
