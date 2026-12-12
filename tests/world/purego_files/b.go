package main

import "github.com/ebitengine/purego"

var (
	abs  func(int32) int32
	labs func(int64) int64
)

// registerB is this file's only use of purego.
func registerB(h uintptr) {
	purego.RegisterLibFunc(&abs, h, "abs")
	purego.RegisterLibFunc(&labs, h, "labs")
}
