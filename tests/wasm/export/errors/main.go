// Misused //go:wasmexport and //go:wasmimport directives: marmot reports
// what gc reports, at the same positions (run.sh compares them).
package main

import "unsafe"

type S struct{ x, y int32 }

func main() {}

//go:wasmexport ok
func ok(int32, unsafe.Pointer) bool { return false }

//go:wasmexport bad1
func bad1(any) {}

//go:wasmexport bad2
func bad2(int) {}

//go:wasmexport bad3
func bad3(S) {}

//go:wasmexport bad4
func bad4() *S { return nil }

//go:wasmexport toomany
func toomany() (int32, int32) { return 0, 0 }

//go:wasmexport bad5
func bad5() string { return "" }

//go:wasmimport env imp
func imp(int) string
