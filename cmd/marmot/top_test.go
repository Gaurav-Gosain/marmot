package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// stdout runs f and returns what it wrote to os.Stdout.
func stdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan []byte)
	go func() { b, _ := io.ReadAll(r); done <- b }()
	defer func() { os.Stdout = old }()
	f()
	w.Close()
	return string(<-done)
}

// marmot top is a command: --help shows its usage and flags, and a
// missing TRACE is a usage error.
func TestTopCommand(t *testing.T) {
	var code int
	out := stdout(t, func() { code = run([]string{"top", "--help"}) })
	if code != 0 {
		t.Errorf("marmot top --help: exit %d", code)
	}
	for _, want := range []string{"marmot top", "-mem", "-frames", "-period", "-once", "MARMOT_TRACE_V2=1"} {
		if !strings.Contains(out, want) {
			t.Errorf("marmot top --help does not show %q:\n%s", want, out)
		}
	}
	oldOut := errOut
	defer func() { errOut = oldOut }()
	var b bytes.Buffer
	errOut = &b
	if code := run([]string{"top"}); code != 2 {
		t.Errorf("marmot top with no TRACE: exit %d, want 2", code)
	}
	if !strings.Contains(b.String(), "TRACE") {
		t.Errorf("marmot top with no TRACE does not name it:\n%s", b.String())
	}
}

// Every marmot command that the docs show exists: the docs said marmot top
// while it was a separate program, and users got error[M0017].
func TestDocsCommandsExist(t *testing.T) {
	root := newRoot()
	var cmds []string
	for _, c := range root.Commands() {
		cmds = append(cmds, c.Name())
		cmds = append(cmds, c.Aliases...)
	}
	cmds = append(cmds, "help", "completion")
	files, err := filepath.Glob(filepath.Join("..", "..", "docs", "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no docs: %v", err)
	}
	// A command line in a code block or in backquotes: "marmot WORD".
	re := regexp.MustCompile("(?m)(?:^ {4}(?:\\$ )?|^\\$ |`)marmot ([a-z][a-z0-9-]*)")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if !slices.Contains(cmds, m[1]) {
				t.Errorf("%s: marmot %s is not a marmot command", f, m[1])
			}
		}
	}
}
