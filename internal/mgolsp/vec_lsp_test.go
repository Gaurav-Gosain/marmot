package mgolsp

import (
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

// lspClient talks to a proxy: requests by id, notifications kept in order.
type lspClient struct {
	t     *testing.T
	w     *golsp.FrameWriter
	msgs  chan message
	notes []message
}

func newClient(t *testing.T, w io.Writer, r io.Reader) *lspClient {
	c := &lspClient{t: t, w: golsp.NewFrameWriter(w), msgs: make(chan message, 1000)}
	go func() {
		rd := newReader(r)
		for {
			m, err := rd.read()
			if err != nil {
				close(c.msgs)
				return
			}
			c.msgs <- m
		}
	}()
	return c
}

// call sends a request and returns its response; notifications that come
// first are kept.
func (c *lspClient) call(id int, method string, params any) message {
	c.t.Helper()
	c.w.Write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	want, _ := json.Marshal(id)
	for {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				c.t.Fatalf("%s: the server stopped", method)
			}
			if got, isResp := m.id(); isResp && m.method() == "" && got == string(want) {
				return m
			}
			if m.method() != "" {
				c.notes = append(c.notes, m)
			}
		case <-time.After(2 * time.Minute):
			c.t.Fatalf("%s: no response", method)
		}
	}
}

// diagnostics waits until the last diagnostics of uri pass ok and returns
// them; at the timeout it fails with the last ones.
func (c *lspClient) diagnostics(uri string, ok func([]string) bool) []string {
	c.t.Helper()
	var last []string
	seen := false
	check := func(m message) bool {
		if m.method() != "textDocument/publishDiagnostics" {
			return false
		}
		v := get[struct {
			URI         string
			Diagnostics []struct{ Message string }
		}](c.t, m["params"])
		if v.URI != uri {
			return false
		}
		last, seen = nil, true
		for _, d := range v.Diagnostics {
			last = append(last, d.Message)
		}
		return ok(last)
	}
	for _, m := range c.notes {
		if check(m) {
			return last
		}
	}
	end := time.After(2 * time.Minute)
	for {
		select {
		case m, open := <-c.msgs:
			if !open {
				c.t.Fatalf("the server stopped; last diagnostics %q", last)
			}
			if check(m) {
				return last
			}
		case <-end:
			c.t.Fatalf("no diagnostics as wanted (got any: %v); last %q", seen, last)
		}
	}
}

func hoverText(t *testing.T, m message) string {
	t.Helper()
	if string(m["result"]) == "null" || m["result"] == nil {
		return ""
	}
	return get[struct {
		Contents struct{ Value string }
	}](t, m["result"]).Contents.Value
}

// TestVecLoweredHoverAndDiagnostics opens examples/mgo/vec/main.mgo as an
// editor does (languageId go), through the proxy with the real type pass
// and marmot's Go server in this process. Operators and swizzles lower
// only after the type pass, so a raw Go error such as "operator + not
// defined on a" means the lowering is not in the path. Hover on a name
// inside lowered code (the a of a+b) must come from the lowered code.
func TestVecLoweredHoverAndDiagnostics(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "examples", "mgo", "vec", "main.mgo")
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// The selector and its receiver have the same spelling but different types.
	text = append(text, "\nfunc collision(xyz vec.Vec4) vec.Vec3 { return xyz.xyz }\n"...)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	// OS pipes, as marmot lsp has with its server: a write does not wait
	// for the server to read while it loads the workspace.
	pipe := func() (*os.File, *os.File) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Close(); w.Close() })
		return r, w
	}
	cr, cw := pipe() // client to proxy
	pr, pw := pipe() // proxy to client
	sr, sw := pipe() // proxy to server
	or, ow := pipe() // server to proxy
	// Tag the real server's report for the regenerated output. The proxy
	// also publishes empty lists before it has any answer from the server.
	const marker = "vec test: checked the lowered output"
	reports, serverOut := pipe()
	go golsp.Serve(golsp.Config{Env: os.Environ(), NoMemoryLimit: true}, sr, serverOut)
	go func() {
		defer ow.Close()
		r, w := newReader(reports), golsp.NewFrameWriter(ow)
		for {
			m, err := r.read()
			if err != nil {
				return
			}
			if m.method() == "textDocument/publishDiagnostics" {
				var v struct {
					URI         string            `json:"uri"`
					Version     int               `json:"version"`
					Diagnostics []json.RawMessage `json:"diagnostics"`
				}
				if json.Unmarshal(m["params"], &v) == nil && v.URI == pathURI(mgo.OutputName(file)) && v.Version == 2 {
					v.Diagnostics = append(v.Diagnostics, raw(map[string]any{"range": rng{}, "message": marker}))
					m["params"] = raw(v)
				}
			}
			if w.Write(m) != nil {
				return
			}
		}
	}()
	go Serve(Config{Env: os.Environ(), Log: t.Logf}, cr, pw, sw, or)
	c := newClient(t, cw, pr)
	c.call(1, "initialize", map[string]any{"rootUri": pathURI(root), "capabilities": map[string]any{}})
	c.w.Write(map[string]any{"jsonrpc": "2.0", "method": "initialized", "params": map[string]any{}})
	c.w.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": pathURI(file), "languageId": "go", "version": 1, "text": string(text)}}})
	// Diagnostics with no error once the type pass has lowered everything.
	ds := c.diagnostics(pathURI(file), func(ds []string) bool {
		return len(ds) > 0 && ds[len(ds)-1] == marker
	})
	if len(ds) != 1 {
		t.Errorf("unexpected diagnostics on the lowered output: %q", ds[:len(ds)-1])
	}
	td := map[string]any{"uri": pathURI(file)}
	if h := hoverText(t, c.call(2, "textDocument/hover", map[string]any{"textDocument": td, "position": at(t, text, "a+b)", 0)})); !strings.Contains(h, "vec.Vec4") {
		t.Errorf("hover on a in a+b: %q, want the variable a of type vec.Vec4", h)
	}
	if h := hoverText(t, c.call(3, "textDocument/hover", map[string]any{"textDocument": td, "position": at(t, text, "a+b)", 2)})); !strings.Contains(h, "vec.Vec4") {
		t.Errorf("hover on b in a+b: %q, want the variable b of type vec.Vec4", h)
	}
	if h := hoverText(t, c.call(4, "textDocument/hover", map[string]any{"textDocument": td, "position": at(t, text, "vec.Vec4{1", 4)})); !strings.Contains(h, "type Vec4") {
		t.Errorf("hover on Vec4: %q", h)
	}
	h := hoverText(t, c.call(5, "textDocument/hover", map[string]any{"textDocument": td, "position": at(t, text, "a.xyz)", 3)}))
	if !strings.Contains(h, "type Vec3") {
		t.Errorf("hover on xyz in a.xyz: %q, want the type of the swizzle, vec.Vec3", h)
	}
	for i, want := range []string{"vec.Vec4", "type Vec3"} {
		h := hoverText(t, c.call(1000+i, "textDocument/hover", map[string]any{"textDocument": td, "position": at(t, text, "xyz.xyz", 4*i+1)}))
		if !strings.Contains(h, want) {
			t.Errorf("hover on xyz.xyz at offset %d: %q, want %s", 4*i+1, h, want)
		}
	}
}

// TestTypePassPanicKeepsServer: a panic in the type pass (an old marmot
// crashed so on examples/mgo/vec) must not stop the server. The .mgo file
// gets a diagnostic with the panic, and requests still reach gopls.
func TestTypePassPanicKeepsServer(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.24\n"), 0o644)
	path := filepath.Join(dir, "a.mgo")
	os.WriteFile(path, []byte(testSrc), 0o644)
	boom := func(string, []mgo.File) mgo.Arity {
		return func([]mgo.Site) (map[mgo.Site]mgo.Result, error) { panic("boom in the type pass") }
	}
	s := newSessionWith(t, Config{TypePass: boom})
	s.toProxy.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": pathURI(path), "languageId": "go", "version": 1, "text": testSrc}}})
	s.server("textDocument/didOpen")
	s.client(func(m message) bool {
		if m.method() != "textDocument/publishDiagnostics" {
			return false
		}
		return strings.Contains(string(m["params"]), "the type pass stopped with an internal error: boom in the type pass")
	})
	s.toProxy.Write(map[string]any{"jsonrpc": "2.0", "id": 9, "method": "textDocument/hover", "params": map[string]any{
		"textDocument": map[string]any{"uri": pathURI(path)}, "position": at(t, []byte(testSrc), "half(s)?", 0)}})
	s.server("textDocument/hover")
}

// TestNameMapsInsideSpan: inside a lowered span a name maps to the same
// name in the output, both ways; text the output does not have maps to the
// span's start.
func TestNameMapsInsideSpan(t *testing.T) {
	src := []byte("x := a+b*a\n")
	out := []byte("x := vec.Add(a, vec.Mul(b, a))\n")
	sm := mgo.SourceMap{Spans: []mgo.Span{{O0: 5, O1: 10, G0: 5, G1: 30}}}
	p := &proxy{docs: map[string]*doc{"a.mgo": {text: src}}}
	genFile := &gen{mgo: "a.mgo", text: out, sm: sm}
	for _, tc := range []struct{ o, g int }{
		{5, 13}, // a
		{7, 24}, // b
		{9, 27}, // the second a
	} {
		for _, width := range []int{0, 1} {
			r := map[string]any{"start": pos{0, tc.g}, "end": pos{0, tc.g + width}}
			p.rangeToMgo(r, genFile)
			if r["start"] != (pos{0, tc.o}) || r["end"] != (pos{0, tc.o + width}) {
				t.Errorf("range [%d,%d) maps to %v, want [%d,%d)", tc.g, tc.g+width, r, tc.o, tc.o+width)
			}
		}
		if g := sm.ToGoText(src, out, tc.o); g != tc.g {
			t.Errorf("ToGoText(%d) = %d, want %d", tc.o, g, tc.g)
		}
		if o := sm.ToMgoText(src, out, tc.g); o != tc.o {
			t.Errorf("ToMgoText(%d) = %d, want %d", tc.g, o, tc.o)
		}
	}
	if g := sm.ToGoText(src, out, 6); g != 5 {
		t.Errorf("ToGoText on + = %d, want the span start 5", g)
	}
	if o := sm.ToMgoText(src, out, 9); o != 5 {
		t.Errorf("ToMgoText on Add = %d, want the span start 5", o)
	}
	if g := sm.ToGoText(src, out, 0); g != 0 {
		t.Errorf("ToGoText before the span = %d", g)
	}
}
