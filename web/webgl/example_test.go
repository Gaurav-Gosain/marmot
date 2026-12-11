package webgl_test

import (
	"fmt"
	"math"

	"github.com/Gaurav-Gosain/marmot/web"
	"github.com/Gaurav-Gosain/marmot/web/webgl"
)

// Clear the canvas to a color that changes over time, once a frame.
func ExampleGetContext() {
	gl, err := webgl.GetContext("canvas")
	if err != nil {
		fmt.Println(err)
		return
	}
	web.OnFrame(func(t float64) {
		w, h, _ := web.FitCanvas("")
		gl.Viewport(0, 0, int32(w), int32(h))
		r := float32(0.5 + 0.5*math.Sin(t/1000))
		gl.ClearColor(r, 0.2, 0.3, 1)
		gl.Clear(webgl.COLOR_BUFFER_BIT)
	})
}
