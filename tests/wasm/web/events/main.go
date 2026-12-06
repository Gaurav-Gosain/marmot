//go:build marmot_web

// The input test of -target web (tests/wasm/web/run.sh, harness.mjs events):
// for five frames the program does not ask for input, then it prints
// "ready" and prints each event that web.Events returns, one line each,
// until a KeyUp of "q".
package main

import (
	"fmt"
	"os"

	"github.com/Gaurav-Gosain/marmot/web"
)

func main() {
	frames := 0
	web.OnFrame(func(float64) {
		if frames++; frames <= 5 {
			if frames == 5 {
				fmt.Println("ready")
			}
			return
		}
		for _, e := range web.Events() {
			fmt.Printf("ev %v x=%g y=%g button=%d buttons=%d id=%d type=%s dx=%g dy=%g key=%q code=%q shift=%t repeat=%t\n",
				e.Kind, e.X, e.Y, e.Button, e.Buttons, e.PointerID, e.PointerType, e.DX, e.DY, e.Key, e.Code, e.Shift, e.Repeat)
			if e.Kind == web.KeyUp && e.Key == "q" {
				os.Exit(0)
			}
		}
	})
	select {}
}
