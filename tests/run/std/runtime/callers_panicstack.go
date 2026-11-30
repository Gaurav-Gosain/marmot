// debug.Stack inside a recovering defer: gc shows the panic frame as
// "panic(...)" and closures as main.main.func1.1 (chi Recoverer parses it).
package main

import (
	"bytes"
	"fmt"
	"runtime/debug"
	"strings"
)

func main() {
	func() {
		defer func() {
			recover()
			for _, l := range bytes.Split(debug.Stack(), []byte("\n")) {
				s := string(l)
				if s == "" || strings.HasPrefix(s, "\t") || strings.HasPrefix(s, "goroutine ") {
					continue
				}
				if i := strings.LastIndex(s, "("); i > 0 {
					s = s[:i]
				}
				fmt.Println(s)
			}
		}()
		panicker()
	}()
}

//go:noinline
func panicker() { panic("boom") }
