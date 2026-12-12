// purego.RegisterLibFunc in two files of one package. marmot gives each call site an adapter
// function; the names must be unique in the package, not per file, and a file whose only use of
// purego is RegisterLibFunc must still compile after the call is rewritten (b.go).
package main

import (
	"fmt"
	"runtime"

	"github.com/ebitengine/purego"
)

func libc() string {
	if runtime.GOOS == "darwin" {
		return "/usr/lib/libSystem.B.dylib"
	}
	return "libc.so.6"
}

var strlen func(string) int

func main() {
	h, err := purego.Dlopen(libc(), purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	purego.RegisterLibFunc(&strlen, h, "strlen")
	registerB(h)
	fmt.Println("strlen:", strlen("marmot"))
	fmt.Println("abs:", abs(-42), "labs:", labs(-7))
}
