// traceauto runs for about 400 ms with goroutines that block on channels
// and allocate, and starts itself once as a child (traced by
// MARMOT_TRACE=v2 without a call to runtime/trace).
package main

import (
	"fmt"
	"os"
	"os/exec"
	"time"
)

func work(d time.Duration) int {
	ch := make(chan []byte)
	done := make(chan int)
	for i := 0; i < 4; i++ {
		go func() {
			n := 0
			for b := range ch {
				n += len(b)
			}
			done <- n
		}()
	}
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		ch <- make([]byte, 4096)
	}
	close(ch)
	n := 0
	for i := 0; i < 4; i++ {
		n += <-done
	}
	return n
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "child" {
		fmt.Println("child", work(400*time.Millisecond) > 0)
		return
	}
	c := exec.Command(os.Args[0], "child")
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Start(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println("parent", work(400*time.Millisecond) > 0)
	if err := c.Wait(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
