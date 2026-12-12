// A Worker that writes a line of 2-, 3- and 4-byte runes to standard
// output one byte at a time, so each rune spans several writes: the log
// must show the line whole (tests/wasm/workers/run.sh).
package main

import (
	"fmt"
	"net/http"
	"os"

	"github.com/Gaurav-Gosain/marmot/workers"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		for _, b := range []byte("héllo €😀\n") {
			os.Stdout.Write([]byte{b})
		}
		fmt.Fprintln(w, "ok")
	})
	workers.Serve(nil)
}
