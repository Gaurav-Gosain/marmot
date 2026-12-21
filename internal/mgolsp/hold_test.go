package mgolsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

// TestHoldGoErrorsUntilTypePass checks that gopls's errors on a .mgo file
// wait for the first type pass of its module. Before it, the lowering
// leaves operators and swizzles as Go, and gopls reports them as errors
// the user did not write.
func TestHoldGoErrorsUntilTypePass(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.24\n"), 0o644)
	src := "package m\n\nfunc f(a, b [4]float32) [4]float32 { return a + b }\n"
	path := filepath.Join(dir, "a.mgo")
	os.WriteFile(path, []byte(src), 0o644)
	out := mgo.OutputName(path)
	block := make(chan struct{})
	pass := func(string, []mgo.File) mgo.Arity {
		return func([]mgo.Site) (map[mgo.Site]mgo.Result, error) { <-block; return nil, nil }
	}
	s := newSessionWith(t, Config{TypePass: pass})
	s.toProxy.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": pathURI(path), "languageId": "go", "version": 1, "text": src}}})
	s.server("textDocument/didOpen")
	isPub := func(m message) bool {
		return m.method() == "textDocument/publishDiagnostics" && strings.Contains(string(m["params"]), "a.mgo")
	}
	s.client(isPub) // the publish of the first lowering
	const goErr = "invalid operation: operator + not defined on a"
	s.srvOut.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": map[string]any{
		"uri": pathURI(out), "diagnostics": []any{map[string]any{"range": rng{pos{2, 44}, pos{2, 45}}, "severity": 1, "source": "compiler", "message": goErr}}}})
	m := s.client(isPub)
	if strings.Contains(string(m["params"]), goErr) {
		t.Fatalf("gopls's error shows before the first type pass ends: %s", m["params"])
	}
	close(block)
	for {
		if m := s.client(isPub); strings.Contains(string(m["params"]), goErr) {
			return // after the type pass, gopls's errors show
		}
	}
}
