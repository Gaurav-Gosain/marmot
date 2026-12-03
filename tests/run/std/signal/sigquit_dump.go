// SIGQUIT prints every goroutine and exits 2, as gc does. A child parks
// goroutines in a channel receive, a sleep and a select, keeps one spinning
// on another thread, then sends itself SIGQUIT; the parent checks the exit
// status and that each goroutine has its header with the wait reason and
// its own function among its frames. The spinning goroutine is listed as
// running (gc prints no frames for it). The parent runs with SIGQUIT as it
// inherits it: ignored in a background shell, where gc still installs its
// handler. Before, marmot printed only its scheduler state, with no stacks,
// and kept an inherited SIG_IGN.
package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
)

//go:noinline
func recvWait(c chan int) { <-c }

//go:noinline
func sleeper() { time.Sleep(time.Hour) }

//go:noinline
func selectWait(a, b chan int) {
	select {
	case <-a:
	case <-b:
	}
}

var spins uint64

//go:noinline
func spinner() {
	for {
		spins++
	}
}

func child() {
	runtime.GOMAXPROCS(4)
	go spinner()
	c := make(chan int)
	go recvWait(c)
	go sleeper()
	go selectWait(make(chan int), make(chan int))
	time.Sleep(200 * time.Millisecond)
	syscall.Kill(os.Getpid(), syscall.SIGQUIT)
	time.Sleep(10 * time.Second)
	fmt.Println("not killed")
}

// A goroutine header: gc adds gp=, m= and mp= after the id when it dumps
// for SIGQUIT.
var header = regexp.MustCompile(`(?m)^goroutine (\d+)( gp=\S+ m=\S+( mp=\S+)?)? \[([^\]]*)\]:`)

// block reports whether a goroutine whose state starts with state has fn
// among its frames (any frames when fn is "").
func block(out, state, fn string) bool {
	for _, b := range strings.Split(out, "\n\n") {
		h := header.FindStringSubmatch(b)
		if h == nil || !strings.HasPrefix(h[4], state) {
			continue
		}
		if fn == "" || strings.Contains(b, fn+"(") {
			return true
		}
	}
	return false
}

func hasGoroutine(out, id string) bool {
	for _, h := range header.FindAllStringSubmatch(out, -1) {
		if h[1] == id {
			return true
		}
	}
	return false
}

func main() {
	if os.Getenv("SIGQUIT_CHILD") == "1" {
		child()
		return
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "SIGQUIT_CHILD=1", "GOTRACEBACK=")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	code := -1
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	s := out.String()
	fmt.Println("exit status 2:", code == 2)
	fmt.Println("SIGQUIT line:", strings.Contains(s, "SIGQUIT: quit"))
	fmt.Println("main goroutine:", hasGoroutine(s, "1"))
	fmt.Println("chan receive in recvWait:", block(s, "chan receive", "main.recvWait"))
	fmt.Println("sleep in sleeper:", block(s, "sleep", "main.sleeper"))
	fmt.Println("select in selectWait:", block(s, "select", "main.selectWait"))
	fmt.Println("running goroutine listed:", block(s, "running", ""))
	if code != 2 || !block(s, "chan receive", "main.recvWait") {
		fmt.Println(s)
	}
}
