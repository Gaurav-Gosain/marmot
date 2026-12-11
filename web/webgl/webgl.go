// Package webgl is WebGL 2 for Go programs built with -target web. The
// methods of Context follow WebGL2RenderingContext: the same names with a
// capital letter, numbers as Go integers and floats, strings as strings,
// and typed arrays as slices. GL constants keep their WebGL names
// (webgl.COLOR_BUFFER_BIT).
//
// The bindings are generated from WebGL's Web IDL by marmot's webidl
// package. A member with no simple Go form (an image source, an any
// argument, a sequence of strings) is not there. A method with an any
// result returns a float64: a boolean is 0 or 1.
//
// Objects (buffers, shaders, uniform locations) are handles into a table
// on the JavaScript side. Release one that the program gets often, such
// as a uniform location that it looks up each frame.
//
// Web builds only: the package works in a program built with marmot build
// -target web. Serve the output directory (see package web). Package web
// gives the frame loop, the size of the canvas and its input.
//
// # Differences from Go
//
// gc has no web target. The package builds for every target, so a program
// that imports it builds and runs its tests on the host. Outside a marmot
// web build, GetContext returns an error, and the methods of a Context
// panic with "webgl: needs marmot build -target web".
package webgl

//go:generate go test ../../internal/webidl -run TestWebGLBindings -update
