package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/golsp"
	"github.com/Gaurav-Gosain/marmot/internal/mgolsp"
)

// cmdLSP implements marmot lsp: a language server for .mgo files on
// stdin and stdout. It runs gopls ($MARMOT_GOPLS, default gopls) and
// shows it the lowered Go of each .mgo file; .go files pass through.
// With MARMOT_GOLSP=1, marmot's own Go language server (internal/golsp)
// takes the place of gopls.
func cmdLSP(args []string) int {
	if len(args) == 1 && args[0] == "-check" {
		// The whole-package check worker of internal/golsp.
		if err := golsp.ServeCheck(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "marmot lsp -check:", err)
			return 1
		}
		return 0
	}
	if len(args) == 1 && args[0] == "-index" {
		// The package index worker of internal/golsp.
		if err := golsp.ServeIndex(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "marmot lsp -index:", err)
			return 1
		}
		return 0
	}
	if len(args) == 2 && args[0] == "-daemon" {
		// The shared daemon that forwarders start.
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot lsp -daemon:", err)
			return 1
		}
		err = golsp.ServeDaemon(golsp.DaemonConfig{
			Socket:  args[1],
			Idle:    10 * time.Minute,
			Worker:  golsp.ExecWorker([]string{exe, "lsp", "-check"}),
			Indexer: golsp.ExecIndexer([]string{exe, "lsp", "-index"}),
			Log:     log.Printf,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot lsp -daemon:", err)
			return 1
		}
		return 0
	}
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "marmot lsp: takes no arguments")
		return 2
	}
	if os.Getenv("MARMOT_GOLSP") == "1" {
		return serveGoLSP()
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

// serveGoLSP serves .go files with internal/golsp, and .mgo files through
// the mgolsp proxy in front of it. The server is the user's shared daemon
// (started on demand); if it cannot be reached, it runs in this process.
func serveGoLSP() int {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot lsp:", err)
		return 1
	}
	start := func(sock, logFile string) error {
		return golsp.StartDetached([]string{exe, "lsp", "-daemon", sock}, logFile)
	}
	if conn, err := golsp.Dial(exe, os.Environ(), start); err == nil {
		err = mgolsp.Serve(mgolsp.Config{Env: os.Environ()}, os.Stdin, os.Stdout, conn, conn)
		_ = conn.Close()
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot lsp:", err)
			return 1
		}
		return 0
	} else {
		fmt.Fprintln(os.Stderr, "marmot lsp: no shared daemon, serving in this process:", err)
	}
	cfg := golsp.Config{Env: os.Environ(), Worker: golsp.ExecWorker([]string{exe, "lsp", "-check"}), Indexer: golsp.ExecIndexer([]string{exe, "lsp", "-index"})}
	toServer, serverIn := io.Pipe()
	serverOut, fromServer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := golsp.Serve(cfg, toServer, fromServer)
		_ = fromServer.Close()
		done <- err
	}()
	err = mgolsp.Serve(mgolsp.Config{Env: os.Environ()}, os.Stdin, os.Stdout, serverIn, serverOut)
	_ = serverIn.Close()
	if serr := <-done; err == nil {
		err = serr
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot lsp:", err)
		return 1
	}
	return 0
}
