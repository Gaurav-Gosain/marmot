// Copyright 2026 The marmot Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build marmot_js

package runtime

import _ "unsafe" // go:linkname

// A GOOS=js program links as a wasip1 reactor: _initialize runs the
// package initializers, and the host (wasm_exec.js) then calls
// marmot_js_start. Every export returns when no goroutine can run, with
// the time to the next timer in nanoseconds (-1: none), and the host calls
// marmot_js_tick when that time has passed. Go never blocks the host's
// event loop.

//go:linkname jsMainMain main.main
func jsMainMain()

//go:linkname jsRunIdle rt_wasm_run_idle
func jsRunIdle() int64

// marmot_js_start runs main.main in a goroutine, so that main can wait
// for the page, and returns when Go is idle. The program exits with code 0
// when main returns, as gc's js/wasm does.
//
//go:wasmexport marmot_js_start
func jsStart() int64 {
	go func() {
		jsMainMain()
		exit(0)
	}()
	return jsRunIdle()
}

// marmot_js_tick runs Go until it is idle again: the host calls it when the
// time that an export returned has passed.
//
//go:wasmexport marmot_js_tick
func jsTick() int64 { return jsRunIdle() }
