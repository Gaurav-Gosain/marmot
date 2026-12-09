// Copyright 2026 The marmot Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build js && wasm

package js

import _ "unsafe" // go:linkname

// Calls from JavaScript into Go (gc's model). A wrapped function
// (_makeFuncWrapper in wasm_exec.js) stores the call in jsGo._pendingEvent
// and calls the export marmot_js_resume, which runs handleEvent: it calls
// the Go function and sets the event's result before the export returns.
//
// From an idle Go (a DOM event, a timer, a promise reaction), the call
// runs on the reactor's main goroutine. Go then runs until no goroutine
// can run, as gc's runtime does before it pauses, and the export returns
// the time to the next timer. A function that blocks holds JavaScript
// until it returns: while it waits for a timer the host waits with it,
// and when it waits for anything else the program stops with gc's
// "all goroutines are asleep - deadlock!".
//
// During a call from Go into JavaScript (a Value.Call whose JavaScript
// calls a wrapped function back), the call is nested: the runtime runs it
// inline on the goroutine that made the call (wasmhost.c), as gc runs it
// on the same goroutine. It must not wait for Go to be idle, since control
// can go back to JavaScript only by returning. The same blocking rules
// hold; the runtime reports a nested deadlock with a hint.

//go:linkname runIdle rt_wasm_run_idle
func runIdle() int64

//go:linkname nestedCalls rt_wasm_nested_calls
func nestedCalls() int32

// marmot_js_resume runs the pending event (gc's resume export). It
// returns the time to Go's next timer in nanoseconds, or -1 when no timer
// waits. A nested call returns -1: the host ignores it, since the export
// that is still running returns the time.
//
//go:wasmexport marmot_js_resume
func resume() int64 {
	handleEvent()
	if nestedCalls() > 0 {
		return -1
	}
	return runIdle()
}
