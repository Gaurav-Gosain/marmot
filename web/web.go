// Package web runs a Go program in a web page. marmot build -target web
// writes the program as app.wasm, with app.mjs (the JavaScript host) and
// index.html beside it.
//
// The program's main runs in a goroutine after the page loads. When every
// goroutine waits (for a timer, a channel, or the browser), control goes
// back to the page. As in Go, the program ends when main returns: a program
// that draws frames keeps main waiting, for example with select {}.
package web
