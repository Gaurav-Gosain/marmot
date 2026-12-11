// Package web runs a Go program in a web page. marmot build -target web
// writes the program as app.wasm, with app.mjs (the JavaScript host) and
// index.html beside it.
//
// The program's main runs in a goroutine after the page loads. When every
// goroutine waits (for a timer, a channel, or the browser), control goes
// back to the page. As in Go, the program ends when main returns: a program
// that draws frames keeps main waiting, for example with select {}.
//
// Build the program, then serve the directory with a static file server:
//
//	marmot build -target web -o site ./cmd/app
//	python3 -m http.server -d site
//
// Then open the page in a browser. The page must come from a server: a
// browser does not run app.wasm from a file URL.
//
// # Differences from Go
//
// gc has no web target. The package builds for every target, so a program
// that imports it builds and runs its tests on the host. Outside a marmot
// web build, OnFrame does nothing, Events returns nil, and CanvasSize and
// FitCanvas return ok false. Package webgl and package wgpu draw on the
// canvas.
package web
