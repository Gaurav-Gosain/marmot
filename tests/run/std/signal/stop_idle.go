// signal.Stop returns only once every signal that arrived before it has
// gone through os/signal, as in gc: after Stop no more values reach the
// channel. A second channel keeps SIGUSR1 handled throughout, so a late
// signal cannot end the process. 300 rounds of: Notify, a burst of
// SIGUSR1 to the process, Stop, drain, then a check that nothing arrives.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	keep := make(chan os.Signal, 1)
	signal.Notify(keep, syscall.SIGUSR1)
	go func() {
		for range keep {
		}
	}()
	late := 0
	for range 300 {
		c := make(chan os.Signal, 1024)
		signal.Notify(c, syscall.SIGUSR1)
		for range 20 {
			syscall.Kill(os.Getpid(), syscall.SIGUSR1)
		}
		signal.Stop(c)
		for len(c) > 0 {
			<-c
		}
		time.Sleep(time.Millisecond)
		late += len(c)
	}
	fmt.Println("values after Stop returned:", late)
}
