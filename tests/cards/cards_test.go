// Package cards checks the card marks of marmot's -release code (MARMOT_WB=cards). A store
// into a small object marks its card once and skips the mark until the next call. In the go
// dialect a runtime call can hide in an op (go.chan_recv blocks, go.new allocates): the store
// after it must mark the card again, or a concurrent cycle that starts while the goroutine is
// parked there loses the store.
package cards

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const src = `package main

type T struct{ a, b *int }

//go:noinline
func recvBetween(t *T, c chan int, p *int) {
	t.a = p
	<-c
	t.b = p
}

//go:noinline
func newBetween(t *T, p *int) *int {
	t.a = p
	q := new(int)
	t.b = p
	return q
}

//go:noinline
func callBetween(t *T, p *int) {
	t.a = p
	sink()
	t.b = p
}

//go:noinline
func sink() {}

func main() {
	c := make(chan int, 1)
	c <- 1
	x := 1
	t := &T{}
	recvBetween(t, c, &x)
	println(newBetween(t, &x) != nil)
	callBetween(t, &x)
}
`

func TestCardAfterCall(t *testing.T) {
	root, _ := filepath.Abs("../..")
	bin := os.Getenv("MARMOT_BIN")
	if bin == "" {
		bin = filepath.Join(root, "build", "bin", "marmot")
	}
	if _, err := os.Stat(bin); err != nil {
		t.Skipf("no marmot at %s", bin)
	}
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module cards\n\ngo 1.24\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"dev", "release"} {
		t.Run(mode, func(t *testing.T) {
			out := filepath.Join(dir, mode+".mlir")
			args := []string{"build", "-nocache", "-emit", "mlir", "-o", out, "."}
			if mode == "release" {
				args = append([]string{"build", "-release"}, args[1:]...)
			}
			cmd := exec.Command(bin, args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "MARMOT_ROOT="+root, "MARMOT_DAEMON=0", "MARMOT_WB=cards", "MARMOT_OUTPUT=plain")
			var log bytes.Buffer
			cmd.Stdout, cmd.Stderr = &log, &log
			if err := cmd.Run(); err != nil {
				t.Fatalf("%v\n%s", err, log.String())
			}
			text, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			for _, fn := range []string{"recvBetween", "newBetween", "callBetween"} {
				body := funcBody(string(text), "main."+fn+"(")
				if body == "" {
					var heads []string
					for l := range strings.SplitSeq(string(text), "\n") {
						if strings.Contains(l, "llvm.func") && strings.Contains(l, fn) {
							heads = append(heads, l)
						}
					}
					t.Fatalf("no function main.%s in the output (%d bytes); headers naming it: %q", fn, len(text), heads)
				}
				// A card mark is a byte store; the two pointer stores into t need one each.
				if n := strings.Count(body, ": i8, !llvm.ptr"); n < 2 {
					t.Errorf("main.%s: %d card marks, want 2 (one before and one after the call)\n%s", fn, n, body)
				}
			}
		})
	}
}

// funcBody returns the text of the llvm.func whose header contains name.
func funcBody(text, name string) string {
	var b strings.Builder
	on := false
	for l := range strings.SplitSeq(text, "\n") {
		if !on && strings.Contains(l, "llvm.func") && strings.Contains(l, name) {
			on = true
		}
		if on {
			b.WriteString(l)
			b.WriteByte('\n')
			if strings.HasPrefix(l, "  }") {
				return b.String()
			}
		}
	}
	return ""
}
