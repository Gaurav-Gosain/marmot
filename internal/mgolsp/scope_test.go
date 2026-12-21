package mgolsp

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

// TestTypePassOpenPackagesOnly checks that the type pass on open asks only
// for the sites of the packages with open .mgo files. Every .mgo file of a
// module is lowered, but typing them all made each open of a file in a
// large module cost 10 to 30 s. A package opened later gets its own pass.
func TestTypePassOpenPackagesOnly(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.24\n"), 0o644)
	src := "package p\n\nfunc f(a, b [4]float32) [4]float32 { return a + b }\n"
	for _, p := range []string{"a", "b"} {
		os.MkdirAll(filepath.Join(dir, p), 0o755)
		os.WriteFile(filepath.Join(dir, p, "x.mgo"), []byte(src), 0o644)
	}
	var mu sync.Mutex
	var asked [][]string // the site dirs of each type pass
	pass := func(string, []mgo.File) mgo.Arity {
		return func(sites []mgo.Site) (map[mgo.Site]mgo.Result, error) {
			var ds []string
			for _, s := range sites {
				ds = append(ds, filepath.Base(filepath.Dir(s.File)))
			}
			mu.Lock()
			asked = append(asked, ds)
			mu.Unlock()
			return nil, nil
		}
	}
	s := newSessionWith(t, Config{TypePass: pass})
	open := func(p string) {
		path := filepath.Join(dir, p, "x.mgo")
		s.toProxy.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
			"textDocument": map[string]any{"uri": pathURI(path), "languageId": "go", "version": 1, "text": src}}})
	}
	wait := func(n int) [][]string {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			mu.Lock()
			if len(asked) >= n {
				a := append([][]string(nil), asked...)
				mu.Unlock()
				return a
			}
			mu.Unlock()
		}
		t.Fatalf("got %d type passes, want %d", len(asked), n)
		return nil
	}
	open("a")
	a := wait(1)
	if len(a[0]) == 0 {
		t.Fatal("the first type pass got no sites")
	}
	for _, d := range a[0] {
		if d != "a" {
			t.Fatalf("the type pass on opening a/x.mgo asked for sites in %s: %v", d, a[0])
		}
	}
	open("b")
	b := wait(2)
	for _, d := range b[1] {
		if d != "b" {
			t.Fatalf("the type pass on opening b/x.mgo asked for sites in %s: %v", d, b[1])
		}
	}
	if len(b[1]) == 0 {
		t.Fatal("opening b/x.mgo started a type pass without sites")
	}
}
