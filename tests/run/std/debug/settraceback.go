// runtime/debug.SetTraceback and GOTRACEBACK on an unrecovered panic, as
// in gc: "all" also prints the other goroutines, "none" in the environment
// prints none, and SetTraceback cannot go below the environment. Before,
// marmot ignored both for panics and always printed the panicking
// goroutine only.
package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

//go:noinline
func waiter(c chan int) { <-c }

func child(level string) {
	if level != "" {
		debug.SetTraceback(level)
	}
	c := make(chan int)
	started := make(chan bool)
	go func() {
		started <- true
		waiter(c)
	}()
	<-started
	// The goroutine runs on after the send: the dump shows it waiting only
	// once it is blocked in waiter. Wait for that, so that a loaded machine
	// does not print it as runnable.
	buf := make([]byte, 1<<16)
	for deadline := time.Now().Add(10 * time.Second); ; runtime.Gosched() {
		s := buf[:runtime.Stack(buf, true)]
		if bytes.Contains(s, []byte("[chan receive]")) && bytes.Contains(s, []byte("main.waiter")) {
			break
		}
		if time.Now().After(deadline) {
			fmt.Println("the waiting goroutine did not block within 10 s")
			os.Exit(2)
		}
	}
	panic("boom")
}

func run(level, env string) string {
	cmd := exec.Command(os.Args[0], level)
	cmd.Env = append(os.Environ(), "TRACEBACK_CHILD=1")
	if env != "" {
		cmd.Env = append(cmd.Env, "GOTRACEBACK="+env)
	}
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func main() {
	if os.Getenv("TRACEBACK_CHILD") == "1" {
		child(os.Args[1])
		return
	}
	for _, c := range []struct{ level, env string }{{"all", ""}, {"none", ""}, {"", "none"}, {"all", "none"}} {
		s := run(c.level, c.env)
		if strings.Contains(s, "did not block") {
			fmt.Println(strings.TrimSpace(s))
		}
		fmt.Printf("SetTraceback(%q) GOTRACEBACK=%q: panic line %v, running goroutine %v, waiting goroutine %v\n",
			c.level, c.env, strings.Contains(s, "panic: boom"), strings.Contains(s, "[running]:"),
			strings.Contains(s, "[chan receive]") && strings.Contains(s, "main.waiter"))
	}
}
