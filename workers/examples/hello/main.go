// A Worker that answers every request: marmot build -target workers.
package main

import (
	"fmt"
	"net/http"

	"github.com/Gaurav-Gosain/marmot/workers"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "hello from Go: %s %s\n", r.Method, r.URL.Path)
	})
	workers.Serve(nil)
}
