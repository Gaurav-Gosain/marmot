package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Two SIGTERMs before the signal loop runs are coalesced and delivered to
// the Notify channel; neither kills the program.
func main() {
	c := make(chan os.Signal, 2)
	signal.Notify(c, syscall.SIGTERM)
	p := os.Getpid()
	syscall.Kill(p, syscall.SIGTERM)
	syscall.Kill(p, syscall.SIGTERM)
	select {
	case s := <-c:
		fmt.Println("got", s)
	case <-time.After(3 * time.Second):
		fmt.Println("timeout")
	}
}
