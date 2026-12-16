// Command frames reports the stack frames of linked wasm modules: for each
// file, the functions whose frame in linear memory is largest
// (wasmfile.Frames). It fails when a frame is larger than -max, by default
// the wasm32 limit (target.WasmFrameMax).
//
//	go run ./tests/wasm/frames [-max N] [-top 5] FILE.wasm...
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/Gaurav-Gosain/marmot/internal/target"
	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
)

func main() {
	max := flag.Int64("max", target.WasmFrameMax(), "fail when a frame is larger than this many bytes (0: report only)")
	top := flag.Int("top", 5, "the frames to list per file")
	flag.Parse()
	status := 0
	for _, p := range flag.Args() {
		b, err := os.ReadFile(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			status = 2
			continue
		}
		fs, err := wasmfile.Frames(b)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", p, err)
			status = 2
			continue
		}
		for i, f := range fs {
			over := *max > 0 && f.Bytes > *max
			if i >= *top && !over {
				continue
			}
			mark := ""
			if over {
				mark = " OVER"
				status = max1(status)
			}
			fmt.Printf("%s: %d bytes (largest object %d) %s%s\n", p, f.Bytes, f.Largest, name(f), mark)
		}
	}
	os.Exit(status)
}

func max1(s int) int {
	if s == 0 {
		return 1
	}
	return s
}

func name(f wasmfile.Frame) string {
	if f.Name != "" {
		return f.Name
	}
	return fmt.Sprintf("func[%d]", f.Func)
}
