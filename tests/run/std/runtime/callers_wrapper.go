// runtime.Caller from a method reached through an interface: gc hides the
// wrapper frame, so the caller of log.Print is at the same skip count as
// with a direct call (zap AddCaller, logrus ReportCaller depend on it).
package main

import (
	"fmt"
	"log"
	"runtime"
	"strings"
)

type W struct{}

func (W) Write(p []byte) (int, error) {
	for i := 1; i <= 3; i++ {
		pc, _, line, _ := runtime.Caller(i)
		name := runtime.FuncForPC(pc).Name()
		if strings.HasPrefix(name, "main.") {
			fmt.Printf("caller %d: %s line %d\n", i, name, line)
		} else {
			fmt.Printf("caller %d: %s\n", i, name)
		}
	}
	return len(p), nil
}

func main() {
	log.New(W{}, "", 0).Print("x")
}
