// A memory fault in C code called through cgo is fatal, as in gc. The
// program runs itself as a child that faults and checks the child's report:
// exit status 2, the signal and cgo lines, the goroutine header and the Go
// frames that called the C function.
package main

/*
static void crash(void) {
	volatile int *p = 0;
	*p = 1;
}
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
func crashHere() {
	C.crash()
}

func main() {
	if os.Getenv("FAULT_REPORT_CHILD") == "1" {
		crashHere()
		return
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "FAULT_REPORT_CHILD=1", "GOTRACEBACK=single")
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
	fmt.Println("signal line:", strings.HasPrefix(e, "SIGSEGV: segmentation violation\n") || strings.HasPrefix(e, "SIGBUS: bus error\n"))
	fmt.Println("cgo line:", strings.Contains(e, "\nsignal arrived during cgo execution\n"))
	fmt.Println("goroutine header:", regexp.MustCompile(`(?m)^goroutine 1 .*:$`).MatchString(e))
	fmt.Println("crashHere frame:", regexp.MustCompile(`(?m)^main\.crashHere\(`).MatchString(e))
	fmt.Println("main frame:", regexp.MustCompile(`(?m)^main\.main\(`).MatchString(e))
}
