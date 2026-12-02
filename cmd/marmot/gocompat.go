package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Tools that run the go command can run marmot in its place, for example
// Next.js route handlers with TURBOPACK_GO=$(command -v marmot). marmot
// builds; go env, go list and go mod go to gc's go command, whose module
// and package answers marmot's loader uses too. The tool's view of the
// files then agrees with what marmot compiles.

// gcGo is gc's go command: $GOROOT/bin/go, else the first go on PATH that
// is not this marmot (a user can link marmot as go).
func gcGo() (string, error) {
	exe := "go"
	if runtime.GOOS == "windows" {
		exe = "go.exe"
	}
	var self os.FileInfo
	if p, err := os.Executable(); err == nil {
		self, _ = os.Stat(p)
	}
	usable := func(p string) bool {
		fi, err := os.Stat(p)
		return err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 && (self == nil || !os.SameFile(fi, self))
	}
	if r := os.Getenv("GOROOT"); r != "" {
		if p := filepath.Join(r, "bin", exe); usable(p) {
			return p, nil
		}
	}
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if d == "" {
			d = "."
		}
		if p := filepath.Join(d, exe); usable(p) {
			return p, nil
		}
	}
	return "", errors.New("no go command found in $GOROOT/bin or on PATH. Install Go, or put its bin directory on PATH")
}

// forwardGo runs gc's go command with args, on marmot's standard input and
// output, and returns its exit status.
func forwardGo(args []string) int {
	g, err := gcGo()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 1
	}
	cmd := exec.Command(g, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		if c := ee.ExitCode(); c > 0 {
			return c
		}
		return 1
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 1
	}
	return 0
}
