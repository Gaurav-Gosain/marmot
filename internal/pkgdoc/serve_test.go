package pkgdoc

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestServeRebuilds serves a copy of the demo module, edits a doc comment
// and waits for the page to change and the reload event to arrive.
func TestServeRebuilds(t *testing.T) {
	src := t.TempDir()
	for _, f := range []string{"go.mod", "demo.go"} {
		b, err := os.ReadFile(filepath.Join("testdata/demo", f))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(src, f), b, 0o644)
	}
	env := append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOPROXY=off")
	out := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pr, pw := io.Pipe()
	go func() {
		Serve(ctx, "127.0.0.1:0", LoadConfig{Dir: src, Patterns: []string{"."}, Env: env}, Options{Out: out}, pw)
		pw.Close()
	}()
	lines := bufio.NewScanner(pr)
	var base string
	for lines.Scan() {
		if u, ok := strings.CutPrefix(lines.Text(), "marmot doc: serving "); ok {
			base = u
			break
		}
	}
	if base == "" {
		t.Fatal("no serving line")
	}
	go io.Copy(io.Discard, pr)
	get := func(path string) string {
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	page := get("example.com/demo/")
	if !strings.Contains(page, "small package for the documentation tests") || !strings.Contains(page, "_marmot_doc/events") {
		t.Fatalf("page lacks its doc or the reload script")
	}
	resp, err := http.Get(base + "_marmot_doc/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	ev := bufio.NewReader(resp.Body)
	ev.ReadString('\n') // ": connected"
	ev.ReadString('\n')
	b, _ := os.ReadFile(filepath.Join(src, "demo.go"))
	b = []byte(strings.Replace(string(b), "small package for the documentation tests", "small package, edited", 1))
	os.WriteFile(filepath.Join(src, "demo.go"), b, 0o644)
	done := make(chan string, 1)
	go func() { l, _ := ev.ReadString('\n'); done <- l }()
	select {
	case l := <-done:
		if !strings.HasPrefix(l, "data: reload") {
			t.Fatalf("event %q, want a reload", l)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no reload event after the edit")
	}
	if page := get("example.com/demo/index.html"); !strings.Contains(page, "small package, edited") {
		t.Error("the page did not change after the edit")
	}
}
