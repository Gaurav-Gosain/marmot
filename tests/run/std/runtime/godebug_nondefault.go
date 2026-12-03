//go:debug panicnil=1

// The runtime counts its own non-default GODEBUG behaviors in
// runtime/metrics, as gc does: each panic(nil) under panicnil=1. gc's
// count of updatemaxprocs=0 comes before internal/godebug registers and is
// dropped, so a child run with that GODEBUG reads 0, as in gc.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime/metrics"
)

func read(name string) uint64 {
	s := []metrics.Sample{{Name: "/godebug/non-default-behavior/" + name + ":events"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return 999
	}
	return s[0].Value.Uint64()
}

func panicNil() (r any) {
	defer func() { r = recover() }()
	panic(nil)
}

func main() {
	if len(os.Args) > 1 {
		fmt.Println("child updatemaxprocs:", read("updatemaxprocs"))
		return
	}
	before := read("panicnil")
	for range 3 {
		if panicNil() != nil {
			fmt.Println("recover returned a value")
		}
	}
	fmt.Println("panicnil events:", read("panicnil")-before)
	fmt.Println("updatemaxprocs:", read("updatemaxprocs"))
	cmd := exec.Command(os.Args[0], "child")
	cmd.Env = append(os.Environ(), "GODEBUG=updatemaxprocs=0")
	out, err := cmd.CombinedOutput()
	fmt.Printf("%s%v\n", out, err)
}
