package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/mgolsp"
)

// cmdLSP implements marmot lsp: a language server for .mgo files on
// stdin and stdout. It runs gopls ($MARMOT_GOPLS, default gopls) and
// shows it the lowered Go of each .mgo file; .go files pass through.
func cmdLSP(args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "marmot lsp: takes no arguments")
		return 2
	}
	argv := strings.Fields(os.Getenv("MARMOT_GOPLS"))
	if len(argv) == 0 {
		argv = []string{"gopls"}
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot lsp:", err)
		return 1
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot lsp:", err)
		return 1
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "marmot lsp: start %s: %v\n", argv[0], err)
		return 1
	}
	err = mgolsp.Serve(mgolsp.Config{Env: os.Environ()}, os.Stdin, os.Stdout, in, out)
	_ = in.Close()
	_ = cmd.Wait()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot lsp:", err)
		return 1
	}
	return 0
}
