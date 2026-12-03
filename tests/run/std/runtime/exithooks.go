//conform:goflags -ldflags=-checklinkname=0

// Exit hooks (internal/runtime/exithook, where a -cover build flushes its
// counters) run as in gc: when main returns and in os.Exit, last added
// first; only the RunOnFailure ones on a non-zero status; none after an
// unrecovered panic. A hook that calls os.Exit or panics is a fatal error.
// The test reaches exithook.Add by linkname, which gc's linker allows only
// with -checklinkname=0 (the conform line above). Each case runs in a child.
package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	_ "unsafe"
)

type hook struct {
	F            func()
	RunOnFailure bool
}

//go:linkname exithookAdd internal/runtime/exithook.Add
func exithookAdd(h hook)

func child(mode string) {
	exithookAdd(hook{F: func() { fmt.Println("hook 1 (only on success)") }})
	exithookAdd(hook{F: func() { fmt.Println("hook 2 (also on failure)") }, RunOnFailure: true})
	switch mode {
	case "exit0":
		os.Exit(0)
	case "exit3":
		os.Exit(3)
	case "panic":
		panic("boom")
	case "hook-exits":
		exithookAdd(hook{F: func() { os.Exit(4) }})
	case "hook-panics":
		exithookAdd(hook{F: func() { panic("in hook") }})
	case "other-goroutine":
		done := make(chan struct{})
		go func() {
			exithookAdd(hook{F: func() { fmt.Println("hook 3 (added by another goroutine)") }})
			close(done)
		}()
		<-done
		go os.Exit(0)
		select {}
	}
	fmt.Println("main returns")
}

func main() {
	if len(os.Args) > 1 {
		child(os.Args[1])
		return
	}
	for _, mode := range []string{"return", "exit0", "exit3", "panic", "hook-exits", "hook-panics", "other-goroutine"} {
		cmd := exec.Command(os.Args[0], mode)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, _ := cmd.Output()
		first, _, _ := strings.Cut(stderr.String(), "\n")
		fmt.Printf("== %s: exit %d\n%sstderr: %s\n", mode, cmd.ProcessState.ExitCode(), out, first)
	}
}
