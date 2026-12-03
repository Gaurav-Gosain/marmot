//go:build marmot_web && wasip1

package webgl

import (
	"errors"
	"unsafe"

	"github.com/Gaurav-Gosain/marmot/internal/hostcall"
	_ "github.com/Gaurav-Gosain/marmot/web" // the start and frame exports
)

//go:wasmimport webgl get_context
func getContext(selector string, webgl2 bool) int32

// GetContext returns the WebGL 2 context of the canvas that selector
// finds (a CSS selector). "canvas" is the program's canvas: the canvas
// that the page gives run, else the first canvas of the page.
func GetContext(selector string) (Context, error) {
	h := getContext(selector, true)
	if h == 0 {
		return Context{}, errors.New("webgl: no WebGL 2 context for " + selector)
	}
	return Context{h}, nil
}

func takeString(h int32) string {
	b, _ := hostcall.Take(h)
	return string(b)
}

func sliceData[T any](s []T) unsafe.Pointer {
	return unsafe.Pointer(unsafe.SliceData(s))
}
