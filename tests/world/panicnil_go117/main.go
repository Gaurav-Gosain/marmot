// The go.mod says go 1.17, so GODEBUG defaults to panicnil=1: recover
// returns nil after panic(nil) (testify's TestDidPanic depends on it).
package main

import "fmt"

func didPanic(f func()) (did bool, msg interface{}) {
	did = true
	defer func() { msg = recover() }()
	f()
	did = false
	return
}

func main() {
	did, msg := didPanic(func() { panic(nil) })
	fmt.Printf("did=%v msg=%T nil=%v\n", did, msg, msg == nil)
}
