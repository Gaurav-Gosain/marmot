package mgolsp

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/golsp"
	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

const testSrc = `package m

import "strconv"

enum Color { Red, Green }

func half(s string) (int, error) {
	n := strconv.Atoi(s)?
	return n / 2, nil
}

func quarter(s string) (int, error) {
	h := half(s)?
	return h / 2, nil
}
`

// session is a proxy between a test client and a fake gopls.
type session struct {
	t       *testing.T
	toProxy *golsp.FrameWriter // the client's writes
	fromPrx *reader            // what the client gets
	srvIn   *reader            // what gopls gets
	srvOut  *golsp.FrameWriter // gopls's writes
	got     chan message       // messages gopls got
	cgot    chan message       // messages the client got
}

func newSession(t *testing.T) *session {
	none := func(string, []mgo.File) mgo.Arity {
		return func([]mgo.Site) (map[mgo.Site]mgo.Result, error) { return nil, nil }
	}
	return newSessionWith(t, Config{TypePass: none})
}

// newSessionWith is newSession with the proxy's Config.
func newSessionWith(t *testing.T, cfg Config) *session {
	cr, cw := io.Pipe() // client to proxy
	pr, pw := io.Pipe() // proxy to client
	sr, sw := io.Pipe() // proxy to server
	or, ow := io.Pipe() // server to proxy
	s := &session{t: t, toProxy: golsp.NewFrameWriter(cw), fromPrx: newReader(pr), srvIn: newReader(sr), srvOut: golsp.NewFrameWriter(ow), got: make(chan message, 100), cgot: make(chan message, 100)}
	go Serve(cfg, cr, pw, sw, or)
	go func() {
		for {
			m, err := s.srvIn.read()
			if err != nil {
				return
			}
			s.got <- m
		}
	}()
	go func() {
		for {
			m, err := s.fromPrx.read()
			if err != nil {
				return
			}
			s.cgot <- m
		}
	}()
	return s
}

// server waits for the first message gopls gets with the method.
func (s *session) server(method string) message {
	s.t.Helper()
	for {
		select {
		case m := <-s.got:
			if m.method() == method || (method == "" && m.method() == "") {
				return m
			}
		case <-time.After(10 * time.Second):
			s.t.Fatalf("gopls got no %s", method)
		}
	}
}

// client waits for the first message the client gets that passes ok.
func (s *session) client(ok func(message) bool) message {
	s.t.Helper()
	for {
		select {
		case m := <-s.cgot:
			if ok(m) {
				return m
			}
		case <-time.After(10 * time.Second):
			s.t.Fatal("the client got no expected message")
		}
	}
}

func get[T any](t *testing.T, m json.RawMessage) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(m, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// at is the position of the first occurrence of sub in text, plus skip
// bytes.
func at(t *testing.T, text []byte, sub string, skip int) pos {
	t.Helper()
	i := bytes.Index(text, []byte(sub))
	if i < 0 {
		t.Fatalf("no %q", sub)
	}
	return position(text, i+skip)
}

// TestProxy runs a scripted session: open a .mgo file, ask for a
// definition, get diagnostics. Every position crosses the source map.
func TestProxy(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.24\n"), 0o644)
	path := filepath.Join(dir, "a.mgo")
	os.WriteFile(path, []byte(testSrc), 0o644)
	out := mgo.OutputName(path)
	s := newSession(t)

	s.toProxy.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": pathURI(path), "languageId": "mgo", "version": 1, "text": testSrc}}})
	open := s.server("textDocument/didOpen")
	td := get[struct {
		TextDocument struct{ URI, Text string } `json:"textDocument"`
	}](t, open["params"]).TextDocument
	if uriPath(td.URI) != out {
		t.Fatalf("gopls opened %s, want %s", td.URI, out)
	}
	want, err := mgo.Gen([]mgo.File{{Name: path, Src: []byte(testSrc)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	gtext := []byte(td.Text)
	if !bytes.Equal(gtext, want[0].Src) {
		t.Fatalf("gopls got\n%s", td.Text)
	}

	// definition of half, asked on the call in quarter (a lowered line).
	use := at(t, []byte(testSrc), "half(s)?", 0)
	s.toProxy.Write(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "textDocument/definition", "params": map[string]any{
		"textDocument": map[string]any{"uri": pathURI(path)}, "position": use}})
	req := s.server("textDocument/definition")
	rp := get[struct {
		TextDocument struct{ URI string } `json:"textDocument"`
		Position     pos
	}](t, req["params"])
	if uriPath(rp.TextDocument.URI) != out || rp.Position != at(t, gtext, "half(s); if", 0) {
		t.Fatalf("definition went to gopls as %s %v", rp.TextDocument.URI, rp.Position)
	}
	def := at(t, gtext, "half(s string)", 0)
	s.srvOut.Write(map[string]any{"jsonrpc": "2.0", "id": 7, "result": []any{map[string]any{
		"uri": pathURI(out), "range": rng{def, pos{def.Line, def.Character + 4}}}}})
	resp := s.client(func(m message) bool { id, ok := m.id(); return ok && id == "7" })
	locs := get[[]struct {
		URI   string
		Range rng
	}](t, resp["result"])
	wdef := at(t, []byte(testSrc), "half(s string)", 0)
	if len(locs) != 1 || uriPath(locs[0].URI) != path || locs[0].Range != (rng{wdef, pos{wdef.Line, wdef.Character + 4}}) {
		t.Fatalf("definition came back as %+v, want %s %v", locs, path, wdef)
	}

	// a gopls diagnostic on h after the edits of its line.
	hg := at(t, gtext, "h / 2", 0)
	s.srvOut.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": map[string]any{
		"uri": pathURI(out), "diagnostics": []any{map[string]any{"range": rng{hg, pos{hg.Line, hg.Character + 1}}, "message": "x"}}}})
	pd := s.client(func(m message) bool {
		if m.method() != "textDocument/publishDiagnostics" {
			return false
		}
		v := get[struct{ Diagnostics []any }](t, m["params"])
		return len(v.Diagnostics) > 0
	})
	ds := get[struct {
		URI         string
		Diagnostics []struct{ Range rng }
	}](t, pd["params"])
	hm := at(t, []byte(testSrc), "h / 2", 0)
	if uriPath(ds.URI) != path || ds.Diagnostics[0].Range.Start != hm {
		t.Fatalf("diagnostic came back as %+v, want %v", ds, hm)
	}

	// formatting answers from marmot fmt, without gopls: the whole text
	// in one edit.
	messy := strings.Replace(testSrc, "enum Color { Red, Green }", "enum   Color {Red,Green}", 1)
	s.toProxy.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didChange", "params": map[string]any{
		"textDocument":   map[string]any{"uri": pathURI(path), "version": 2},
		"contentChanges": []any{map[string]any{"text": messy}}}})
	s.toProxy.Write(map[string]any{"jsonrpc": "2.0", "id": 9, "method": "textDocument/formatting", "params": map[string]any{
		"textDocument": map[string]any{"uri": pathURI(path)}, "options": map[string]any{"tabSize": 4, "insertSpaces": false}}})
	fr := s.client(func(m message) bool { id, ok := m.id(); return ok && id == "9" })
	edits := get[[]struct {
		Range   rng
		NewText string
	}](t, fr["result"])
	if len(edits) != 1 || edits[0].NewText != testSrc || edits[0].Range != (rng{pos{}, position([]byte(messy), len(messy))}) {
		t.Fatalf("formatting gave %+v", edits)
	}

	// inlay hints: a hint in the text of the user maps to the .mgo file,
	// a hint inside text the lowering wrote is dropped.
	s.toProxy.Write(map[string]any{"jsonrpc": "2.0", "id": 10, "method": "textDocument/inlayHint", "params": map[string]any{
		"textDocument": map[string]any{"uri": pathURI(path)}, "range": rng{pos{}, pos{20, 0}}}})
	s.server("textDocument/inlayHint")
	s.srvOut.Write(map[string]any{"jsonrpc": "2.0", "id": 10, "result": []any{
		map[string]any{"position": at(t, gtext, "h / 2", 1), "label": "user", "kind": 1},
		map[string]any{"position": at(t, gtext, "half(s); if", 9), "label": "lowered", "kind": 2},
	}})
	ir := s.client(func(m message) bool { id, ok := m.id(); return ok && id == "10" })
	hints := get[[]struct {
		Position pos
		Label    string
	}](t, ir["result"])
	if wh := at(t, []byte(testSrc), "h / 2", 1); len(hints) != 1 || hints[0].Label != "user" || hints[0].Position != wh {
		t.Fatalf("inlay hints came back as %+v, want user at %v", hints, wh)
	}

	// gopls's warning about edits to a generated file does not reach the
	// editor (the editor edits the .mgo file). Other messages do.
	s.srvOut.Write(map[string]any{"jsonrpc": "2.0", "method": "window/showMessage", "params": map[string]any{"type": 2, "message": "Warning: editing a.mgo.go, a generated file."}})
	s.srvOut.Write(map[string]any{"jsonrpc": "2.0", "method": "window/showMessage", "params": map[string]any{"type": 3, "message": "other"}})
	sm := s.client(func(m message) bool { return m.method() == "window/showMessage" })
	if v := get[struct{ Message string }](t, sm["params"]); v.Message != "other" {
		t.Fatalf("the editor got %q", v.Message)
	}

	// a .go request passes through unchanged.
	gofile := pathURI(filepath.Join(dir, "x.go"))
	s.toProxy.Write(map[string]any{"jsonrpc": "2.0", "id": 8, "method": "textDocument/hover", "params": map[string]any{
		"textDocument": map[string]any{"uri": gofile}, "position": pos{3, 4}}})
	hv := s.server("textDocument/hover")
	hp := get[struct {
		TextDocument struct{ URI string } `json:"textDocument"`
		Position     pos
	}](t, hv["params"])
	if hp.TextDocument.URI != gofile || hp.Position != (pos{3, 4}) {
		t.Fatalf("a .go request changed: %+v", hp)
	}
}

// TestPositions checks offset and position on UTF-16 text.
func TestPositions(t *testing.T) {
	text := []byte("a\nxé𝄞y\n")
	for off, want := range map[int]pos{0: {0, 0}, 2: {1, 0}, 3: {1, 1}, 5: {1, 2}, 9: {1, 4}} {
		if got := position(text, off); got != want {
			t.Errorf("position(%d) = %v, want %v", off, got, want)
		}
		if got := offset(text, want); got != off {
			t.Errorf("offset(%v) = %d, want %d", want, got, off)
		}
	}
}
