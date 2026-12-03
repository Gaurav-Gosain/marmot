//go:build !(marmot_web && wasip1)

package web

// OnFrame does nothing outside a marmot web build.
func OnFrame(f func(t float64)) {}

// CanvasSize returns ok false outside a marmot web build.
func CanvasSize(selector string) (width, height int, ok bool) { return 0, 0, false }

// FitCanvas returns ok false outside a marmot web build.
func FitCanvas(selector string) (width, height int, ok bool) { return 0, 0, false }
