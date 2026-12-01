// abort() in C code called through cgo is fatal, as in gc. libc's abort has
// no frame pointers, so the report must find the Go frames past it. The
// program runs itself as a child that aborts and checks the child's report:
// exit status 2, the signal and cgo lines, the goroutine header and the Go
// frames that called the C function.
package main

/*
#include <stdlib.h>
static void boom(void) { abort(); }
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

//go:noinline
func callAbort() {
	C.boom()
}

func main() {
	if os.Getenv("ABORT_REPORT_CHILD") == "1" {
		callAbort()
		return
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "ABORT_REPORT_CHILD=1", "GOTRACEBACK=single")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	var ee *exec.ExitError
	code := -1
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	}
	e := stderr.String()
	fmt.Println("exit status:", code)
	fmt.Println("signal line:", strings.HasPrefix(e, "SIGABRT: abort\n"))
	fmt.Println("cgo line:", strings.Contains(e, "\nsignal arrived during cgo execution\n"))
	fmt.Println("goroutine header:", regexp.MustCompile(`(?m)^goroutine 1 .*:$`).MatchString(e))
	fmt.Println("callAbort frame:", regexp.MustCompile(`(?m)^main\.callAbort\(`).MatchString(e))
	fmt.Println("main frame:", regexp.MustCompile(`(?m)^main\.main\(`).MatchString(e))
	if code != 2 {
		fmt.Fprint(os.Stderr, e)
	}
}
