package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
)

// A child shares the memory and the stack of its parent until it runs its
// program. The parent must find both as it left them, while other
// goroutines allocate, collect and start programs too.

type frame struct {
	a [64]int
	s string
	p *int
}

//go:noinline
func start(i, depth int, f frame) (string, int) {
	if depth > 0 {
		f.a[depth%64] += i
		out, n := start(i, depth-1, f)
		return out, n + f.a[depth%64] + *f.p
	}
	cmd := exec.Command("/bin/sh", "-c", "echo $V $0", fmt.Sprint(i))
	cmd.Env = []string{"V=" + f.s}
	cmd.Dir = "/"
	if i%3 == 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	out, err := cmd.Output()
	if err != nil {
		panic(err)
	}
	return strings.TrimSpace(string(out)), f.a[1]
}

func main() {
	var stop atomic.Bool
	var busy sync.WaitGroup
	for range 4 {
		busy.Go(func() {
			var keep [][]byte
			for !stop.Load() {
				keep = append(keep, make([]byte, 1000))
				if len(keep) > 5000 {
					keep = nil
					runtime.GC()
				}
			}
		})
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGHUP)

	var bad atomic.Int64
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 40 {
				one := 1
				want := fmt.Sprintf("v%d %d", g, g*100+i)
				out, n := start(g*100+i, 10, frame{s: fmt.Sprint("v", g), p: &one})
				if out != want || n != 11*(g*100+i)+10 {
					bad.Add(1)
				}
				_, err := exec.Command("/nonexistent/prog").Output()
				if !errors.Is(err, fs.ErrNotExist) {
					bad.Add(1)
				}
				bad2 := exec.Command("/bin/true")
				bad2.Dir = "/nonexistent"
				if err := bad2.Run(); !errors.Is(err, fs.ErrNotExist) {
					bad.Add(1)
				}
			}
		})
	}
	wg.Wait()
	stop.Store(true)
	busy.Wait()
	fmt.Println("bad", bad.Load())

	kill := exec.Command("/bin/sh", "-c", "kill -TERM $$; sleep 5")
	err := kill.Run()
	var ee *exec.ExitError
	fmt.Println(errors.As(err, &ee) && ee.Sys().(syscall.WaitStatus).Signal() == syscall.SIGTERM)
	var b bytes.Buffer
	cat := exec.Command("cat")
	cat.Stdin, cat.Stdout = strings.NewReader(strings.Repeat("x", 1<<20)), &b
	fmt.Println(cat.Run(), b.Len())
	p, err := os.StartProcess("/bin/sh", []string{"sh", "-c", "exit 7"}, &os.ProcAttr{})
	if err != nil {
		panic(err)
	}
	st, err := p.Wait()
	fmt.Println(st.ExitCode(), err)
}
