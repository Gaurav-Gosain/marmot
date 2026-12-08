package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

// signal.Stop restores the action the program started with: a child started
// with SIGHUP ignored keeps ignoring it after Notify and Stop.
func main() {
	if len(os.Args) > 1 {
		c := make(chan os.Signal, 1)
		signal.Notify(c, syscall.SIGHUP)
		signal.Stop(c)
		syscall.Kill(os.Getpid(), syscall.SIGHUP)
		time.Sleep(50 * time.Millisecond)
		fmt.Println("survived")
		return
	}
	signal.Ignore(syscall.SIGHUP)
	out, err := exec.Command(os.Args[0], "child").CombinedOutput()
	fmt.Printf("%s%v\n", out, err)
}
