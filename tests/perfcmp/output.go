package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// checkOutput runs each binary once, before timing, including binaries that
// -skip-identical may skip. Join the streams in bench/cmd/bench's order.
func checkOutput(repo string, p program, sides []side, bins [2]string) error {
	var got [2]string
	for i, bin := range bins {
		cmd := programCommand(sides[i], p, bin)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := startPinned(cmd, pinned); err != nil {
			return fmt.Errorf("start %s: %w", sides[i].label, err)
		}
		if err := cmd.Wait(); err != nil {
			return fmt.Errorf("run %s: %w", sides[i].label, err)
		}
		got[i] = stdout.String() + stderr.String()
	}
	name := p.name
	if p.base != "" {
		name = p.base
	}
	want, err := os.ReadFile(filepath.Join(repo, "bench", "expected", name+".txt"))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return compareOutput(got, want)
}

// A nil reference means the program has no golden. An empty file requires
// empty output. Show the first difference for each failing comparison.
func compareOutput(got [2]string, want []byte) error {
	var diffs []string
	compare := func(left, a, right, b string) {
		if a == b {
			return
		}
		for line := 1; a != "" || b != ""; line++ {
			x, restA := outputLine(a)
			y, restB := outputLine(b)
			if x != y {
				diffs = append(diffs, fmt.Sprintf("line %d, %s %s, %s %s", line, left, x, right, y))
				return
			}
			a, b = restA, restB
		}
	}
	compare("A", got[0], "B", got[1])
	if want != nil {
		ref := string(want)
		compare("A", got[0], "expected", ref)
		compare("B", got[1], "expected", ref)
	}
	if len(diffs) != 0 {
		return fmt.Errorf("output differs on %s", strings.Join(diffs, ". "))
	}
	return nil
}

// Include the newline in each quoted line so a missing final newline
// remains visible. A missing line is different from a blank one.
func outputLine(s string) (quoted, rest string) {
	if s == "" {
		return "<EOF>", ""
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strconv.Quote(s[:i+1]), s[i+1:]
	}
	return strconv.Quote(s), ""
}
