package web_test

import (
	"fmt"

	"github.com/Gaurav-Gosain/marmot/web"
)

// A program that draws a frame each time the browser draws one. main
// returns, and the frames go on.
func ExampleOnFrame() {
	frames := 0
	web.OnFrame(func(t float64) {
		frames++
		if frames == 600 {
			fmt.Printf("600 frames in %.1f s\n", t/1000)
			web.OnFrame(nil) // stop: the program ends
		}
	})
}

// A frame function reads the input of the canvas once a frame. Here a drag
// with the main button moves a position, and the arrow keys move it too.
func ExampleEvents() {
	var x, y float64
	dragging := false
	web.OnFrame(func(t float64) {
		for _, e := range web.Events() {
			switch e.Kind {
			case web.PointerDown:
				dragging = e.Button == 0
			case web.PointerUp, web.PointerCancel:
				dragging = false
			case web.PointerMove:
				if dragging {
					x, y = e.X, e.Y
				}
			case web.KeyDown:
				switch e.Key {
				case "ArrowLeft":
					x -= 10
				case "ArrowRight":
					x += 10
				}
			}
		}
		_ = y // draw at x, y
	})
}

// A WebGL program sets the drawing size of the canvas to its size on the
// page each frame, so the picture stays sharp when the page changes size.
func ExampleFitCanvas() {
	web.OnFrame(func(t float64) {
		w, h, ok := web.FitCanvas("")
		if !ok {
			web.OnFrame(nil)
			fmt.Println("the page has no canvas")
			return
		}
		_, _ = w, h // set the viewport to w, h and draw
	})
}

// The size of a canvas that a CSS selector names.
func ExampleCanvasSize() {
	if w, h, ok := web.CanvasSize("#game"); ok {
		fmt.Println("canvas", w, "x", h)
	}
}
