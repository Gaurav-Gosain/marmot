// Command lines runs the checks of tests/nightly.txt or tests/weekly.txt:
//
//	go run ./tests/lines nightly
//	go run ./tests/lines weekly
//
// It runs each line with sh from the root of the tree, one after the other,
// and prints the exit code and the time of each line. It exits 1 if a line
// fails, and 2 if the list has no lines or cannot be read: a run that checks
// nothing is not a pass.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "nightly" && os.Args[1] != "weekly") {
		fmt.Fprintln(os.Stderr, "usage: go run ./tests/lines nightly|weekly")
		os.Exit(2)
	}
	root, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	lines, err := readLines(filepath.Join(root, "tests", os.Args[1]+".txt"))
	if err != nil {
		fail(err)
	}
	bad := 0
	for _, l := range lines {
		fmt.Printf("== %s\n", l)
		start := time.Now()
		cmd := exec.Command("sh", "-c", l)
		cmd.Dir, cmd.Stdout, cmd.Stderr = root, os.Stdout, os.Stderr
		code := 0
		if err := cmd.Run(); err != nil {
			code = -1
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			}
			bad++
		}
		fmt.Printf("== exit %d, %.0f s: %s\n", code, time.Since(start).Seconds(), l)
	}
	fmt.Printf("lines: %d of %d %s lines pass\n", len(lines)-bad, len(lines), os.Args[1])
	if bad > 0 {
		os.Exit(1)
	}
}

// readLines returns the commands of a list: one per line, without blank
// lines and # comments. A list with no command is an error.
func readLines(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s has no commands", path)
	}
	return out, nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "lines:", err)
	os.Exit(2)
}
