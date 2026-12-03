//go:debug panicnil=1

// A //go:debug line (or an old go line in go.mod) sets the program's
// default GODEBUG, and the runtime follows it: with panicnil=1, recover
// returns nil after panic(nil), as before Go 1.21 (testify's TestDidPanic
// needs it: its go.mod says go 1.17). Before, the default reached only the
// build info, and recover returned a *runtime.PanicNilError.
package main

import (
	"fmt"
	"os"
	"os/exec"
)

func recovered(f func()) (did bool, v any) {
	did = true
	defer func() { v = recover() }()
	f()
	did = false
	return
}

func main() {
	did, v := recovered(func() { panic(nil) })
	fmt.Printf("panic(nil): did %v, recover %v\n", did, v)
	did, v = recovered(func() { panic("x") })
	fmt.Printf("panic(\"x\"): did %v, recover %v\n", did, v)
	if os.Getenv("PANICNIL_CHILD") == "1" {
		return
	}
	// GODEBUG in the environment wins over the default.
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "PANICNIL_CHILD=1", "GODEBUG=panicnil=0")
	out, err := cmd.CombinedOutput()
	fmt.Printf("GODEBUG=panicnil=0: %s", out)
	if err != nil {
		fmt.Println(err)
	}
}
