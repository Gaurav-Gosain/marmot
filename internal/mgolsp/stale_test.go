package mgolsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

// TestNoStaleGoErrorsAfterTypePass checks that gopls's errors for an old
// text of an output are not shown once the output changed. When the type
// pass lowers an operator, the proxy sends gopls the new text; the errors
// gopls reported on the old text (the operator left as Go) no longer apply
// until gopls reports on the new one.
func TestNoStaleGoErrorsAfterTypePass(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.24\n"), 0o644)
	src := "package m\n\nfunc f(a, b [4]float32) [4]float32 { return a + b }\n"
	path := filepath.Join(dir, "a.mgo")
	os.WriteFile(path, []byte(src), 0o644)
	out := mgo.OutputName(path)
	op := strings.Index(src, "a + b")
	block := make(chan struct{})
	pass := func(string, []mgo.File) mgo.Arity {
		return func(sites []mgo.Site) (map[mgo.Site]mgo.Result, error) {
			<-block
			res := map[mgo.Site]mgo.Result{}
			for _, s := range sites {
				if s.IsArrays() {
					res[s] = mgo.Result{Arrays: true, Edits: []mgo.Edit{{Start: op, End: op + 5, Text: "add(a, b)"}}}
				}
			}
			return res, nil
		}
	}
	s := newSessionWith(t, Config{TypePass: pass})
	s.toProxy.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": pathURI(path), "languageId": "go", "version": 1, "text": src}}})
	s.server("textDocument/didOpen")
	isPub := func(m message) bool {
		return m.method() == "textDocument/publishDiagnostics" && strings.Contains(string(m["params"]), "a.mgo")
	}
	const goErr = "invalid operation: operator + not defined on a"
	s.srvOut.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": map[string]any{
		"uri": pathURI(out), "version": 1, "diagnostics": []any{map[string]any{"range": rng{pos{2, 44}, pos{2, 45}}, "severity": 1, "source": "compiler", "message": goErr}}}})
	close(block)
	ch := s.server("textDocument/didChange")
	if !strings.Contains(string(ch["params"]), "add(a, b)") {
		t.Fatalf("the type pass did not lower the operator: %s", ch["params"])
	}
	// gopls reports late on the old text: the proxy must drop it.
	s.srvOut.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": map[string]any{
		"uri": pathURI(out), "version": 1, "diagnostics": []any{map[string]any{"range": rng{pos{2, 44}, pos{2, 45}}, "severity": 1, "source": "compiler", "message": goErr}}}})
	// Then on the new text, with a marker: the proxy handles gopls's
	// messages in order, so every publish before the marker's is checked.
	const marker = "a report on the new text"
	s.srvOut.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": map[string]any{
		"uri": pathURI(out), "version": 2, "diagnostics": []any{map[string]any{"range": rng{pos{2, 0}, pos{2, 4}}, "severity": 3, "source": "test", "message": marker}}}})
	for n := 1; ; n++ {
		m := s.client(isPub)
		if strings.Contains(string(m["params"]), goErr) {
			t.Fatalf("publish %d shows an error of the old output text: %s", n, m["params"])
		}
		if strings.Contains(string(m["params"]), marker) {
			return
		}
	}
}
