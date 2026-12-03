//go:build marmot_web && wasip1

package web

import (
	"os"
	_ "unsafe" // go:linkname

	"github.com/Gaurav-Gosain/marmot/internal/hostcall"
)

// The host side is the web object of app.mjs.

//go:wasmimport web request_frame
func requestFrame()

//go:wasmimport web canvas_size
func canvasSize(selector string, wh *[2]uint32, fit bool) bool

// mainMain is the program's main.main. -target web links a reactor that
// does not run it (codegen's Reactor without ReactorMain); marmot_web_start
// runs it in a goroutine, so that main can wait for the browser.
//
//go:linkname mainMain main.main
func mainMain()

//go:wasmexport marmot_web_start
func exportStart() int64 {
	go func() {
		mainMain()
		mainDone = true
		// A program that draws frames lives on after main returns, until
		// OnFrame(nil).
		if frameFunc == nil {
			os.Exit(0)
		}
	}()
	return hostcall.RunIdle()
}

var (
	frameFunc    func(t float64)
	frameRunning bool
	mainDone     bool
)

// marmot_web_frame runs the frame function in a goroutine, so that it can
// wait for the browser (a buffer mapping, for example). The next frame is
// asked for when it returns.
//
//go:wasmexport marmot_web_frame
func exportFrame(t float64) int64 {
	if f := frameFunc; f != nil && !frameRunning {
		frameRunning = true
		go func() {
			f(t)
			frameRunning = false
			if frameFunc != nil {
				requestFrame()
			}
		}()
	}
	return hostcall.RunIdle()
}

// OnFrame calls f once for each frame that the browser draws
// (requestAnimationFrame), with the frame time in milliseconds. A call of
// OnFrame replaces the function of an earlier call. OnFrame(nil) stops the
// calls. f runs in a goroutine of its own. A frame that has not returned
// when the next frame starts makes the browser skip that frame.
//
// main can return after OnFrame: the program then runs until OnFrame(nil)
// or os.Exit.
func OnFrame(f func(t float64)) {
	start := frameFunc == nil && f != nil && !frameRunning
	frameFunc = f
	if start {
		requestFrame()
	}
	if f == nil && mainDone {
		os.Exit(0)
	}
}

// CanvasSize returns the size in device pixels of the canvas that selector
// names (a CSS selector; "" is the program's canvas: the canvas that the
// page gives run, else the first canvas of the page). ok is false when
// there is no such canvas.
func CanvasSize(selector string) (width, height int, ok bool) {
	return size(selector, false)
}

// FitCanvas is CanvasSize, and it also sets the canvas's drawing size
// (its width and height) to that size. A WebGL program calls it each
// frame. A WebGPU surface sets the drawing size itself.
func FitCanvas(selector string) (width, height int, ok bool) {
	return size(selector, true)
}

func size(selector string, fit bool) (int, int, bool) {
	if selector == "" {
		selector = "canvas"
	}
	var wh [2]uint32
	if !canvasSize(selector, &wh, fit) {
		return 0, 0, false
	}
	return int(wh[0]), int(wh[1]), true
}
