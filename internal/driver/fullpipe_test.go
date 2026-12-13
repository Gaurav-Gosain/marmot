//go:build linux || darwin

package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestPanicFullPipe runs a program that panics with a 200 KB message while
// its stderr is a non-blocking pipe that nobody reads yet, as when node
// spawns a program with inherited stdio. The pipe fills at 64 KB and write
// returns EAGAIN. The whole message must arrive once the reader starts.
// Bug class: runtime writes that stop at EAGAIN or a short count, which cut
// panic text and fatal reports (rt_write and the C core's write_all, before
// rt_write_full).
func TestPanicFullPipe(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	const src = `package main

import "strings"

func main() {
	panic(strings.Repeat("x", 200000) + " END-OF-PANIC")
}
`
	dir := t.TempDir()
	prog := filepath.Join(dir, "prog")
	for name, text := range map[string]string{
		filepath.Join(prog, "go.mod"):  "module example.com/fullpipe\n\ngo 1.24\n",
		filepath.Join(prog, "main.go"): src,
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("MARMOT_TIER1", "0")
	exe := filepath.Join(dir, "panics")
	if _, err := Build(Config{Root: root, Dir: prog, Output: exe, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
		Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}); err != nil {
		t.Fatal(err)
	}

	// A raw pipe and ForkExec: os/exec calls Fd, which makes an *os.File
	// blocking again, so the child would never see O_NONBLOCK.
	var p [2]int
	if err := syscall.Pipe(p[:]); err != nil {
		t.Fatal(err)
	}
	r, w := p[0], p[1]
	defer syscall.Close(r)
	if err := syscall.SetNonblock(w, true); err != nil {
		t.Fatal(err)
	}
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	pid, err := syscall.ForkExec(exe, []string{exe}, &syscall.ProcAttr{Files: []uintptr{null.Fd(), null.Fd(), uintptr(w)}})
	syscall.Close(w)
	if err != nil {
		t.Fatal(err)
	}
	// Let the program fill the pipe and meet EAGAIN before anyone reads.
	time.Sleep(500 * time.Millisecond)
	var out bytes.Buffer
	buf := make([]byte, 1<<16)
	for {
		n, err := syscall.Read(r, buf)
		if n > 0 {
			out.Write(buf[:n])
		}
		if n <= 0 || err != nil {
			break
		}
	}
	var ws syscall.WaitStatus
	if _, err := syscall.Wait4(pid, &ws, 0, nil); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if ws.ExitStatus() != 2 || !strings.Contains(got, " END-OF-PANIC") || !strings.Contains(got, "goroutine 1") {
		tail := got
		if len(tail) > 300 {
			tail = "..." + tail[len(tail)-300:]
		}
		t.Fatalf("exit %d, %d bytes of stderr; want exit 2 and the whole panic message and the goroutine trace. Tail: %q", ws.ExitStatus(), len(got), tail)
	}
}
