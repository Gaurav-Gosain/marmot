package mgolsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/format"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

// Config sets up a proxy.
type Config struct {
	// Env is the environment of the go command of the type pass.
	Env []string
	// TypePass, if set, replaces the type pass (mgo.PackagesArity); tests
	// use it.
	TypePass func(dir string, files []mgo.File) mgo.Arity
	// Log, if set, gets one line per event worth a trace.
	Log func(format string, args ...any)
}

// doc is a .mgo file the proxy knows: open in the editor, or read from disk.
type doc struct {
	text []byte
	open bool
	errs []mgo.Error // gen errors
	root string      // its module root, "" until a lowering saw it
	// crash and passCrash are the messages of a panic in the lowering and
	// in the type pass, shown as diagnostics; "" when they ran.
	crash, passCrash string
}

// gen is an output that gopls sees as an open document.
type gen struct {
	mgo     string // path of the .mgo file
	text    []byte
	sm      mgo.SourceMap
	version int
	diags   []any // the last diagnostics gopls published for it, mapped
}

type passState uint8

const (
	passIdle passState = iota
	passRunning
	passSaved // a save requires another full pass after this one
)

type proxy struct {
	cfg     Config
	client  *outbox
	server  *outbox
	mu      sync.Mutex
	docs    map[string]*doc // by .mgo path
	gens    map[string]*gen // by output path
	byMgo   map[string]*gen // by .mgo path
	roots   map[string]bool // module roots with .mgo files open
	arity   map[string]mgo.Result
	pending map[string]*gen      // client request id: the gen of its document, or nil
	typing  map[string]passState // by module root
	// typed holds the package directories whose first type pass ended.
	// Before it, gopls's errors on their outputs are held back: the
	// lowering leaves operators and swizzles as Go, which gopls reports.
	// A file no editor opened stays held: its package is never typed.
	typed           map[string]bool
	beforeTypeRegen func() // test hook for reports just before regeneration
}

// Serve runs the proxy until the client or the server stops. client is the
// editor's side; server is gopls (its stdin and stdout).
func Serve(cfg Config, clientIn io.Reader, clientOut io.Writer, serverIn io.Writer, serverOut io.Reader) error {
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	// Each reader and each outbox can report once, even after Serve returns.
	errc := make(chan error, 4)
	p := &proxy{
		cfg: cfg, client: newOutbox(clientOut, errc), server: newOutbox(serverIn, errc),
		docs: map[string]*doc{}, gens: map[string]*gen{}, byMgo: map[string]*gen{},
		roots: map[string]bool{}, arity: map[string]mgo.Result{}, pending: map[string]*gen{}, typing: map[string]passState{}, typed: map[string]bool{},
	}
	defer p.client.close()
	defer p.server.close()
	go func() { errc <- p.fromServer(newReader(serverOut)) }()
	go func() { errc <- p.fromClient(newReader(clientIn)) }()
	err := <-errc
	if err == io.EOF {
		err = nil
	}
	return err
}

// fromClient handles the editor's messages.
func (p *proxy) fromClient(r *reader) error {
	for {
		m, err := r.read()
		if err != nil {
			return err
		}
		method := m.method()
		id, isReq := m.id()
		var td struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		}
		_ = json.Unmarshal(m["params"], &td)
		path := uriPath(td.TextDocument.URI)
		if !isMgo(path) {
			if isReq && method != "" {
				p.mu.Lock()
				p.pending[id] = nil
				p.mu.Unlock()
			}
			if method == "exit" {
				if err := p.server.Write(m); err != nil {
					return err
				}
				return p.server.flush()
			}
			if err := p.server.Write(m); err != nil {
				return err
			}
			continue
		}
		switch method {
		case "textDocument/didOpen", "textDocument/didChange", "textDocument/didClose", "textDocument/didSave":
			p.document(method, path, m["params"])
		case "textDocument/formatting":
			if isReq {
				_ = p.client.Write(message{"jsonrpc": raw("2.0"), "id": m["id"], "result": raw(p.format(path))})
			}
		case "textDocument/semanticTokens/full", "textDocument/semanticTokens/range", "textDocument/semanticTokens/full/delta",
			"textDocument/rangeFormatting", "textDocument/onTypeFormatting":
			if isReq {
				_ = p.client.Write(message{"jsonrpc": raw("2.0"), "id": m["id"], "result": raw(nil)})
			}
		default:
			if !isReq {
				continue // notifications on .mgo files gopls cannot use
			}
			p.mu.Lock()
			g := p.byMgo[path]
			var params any
			if g != nil {
				params = p.toGo(decode(m["params"]), g, path)
			}
			p.pending[id] = g
			p.mu.Unlock()
			if g == nil {
				_ = p.client.Write(message{"jsonrpc": raw("2.0"), "id": m["id"], "result": raw(nil)})
				continue
			}
			m["params"] = raw(params)
			if err := p.server.Write(m); err != nil {
				return err
			}
		}
	}
}

// format answers textDocument/formatting on a .mgo file with marmot fmt
// (mgo.Format over gofmt): one edit that replaces the whole text, no
// edit when the text is formatted, and no answer (null) for a file that
// does not parse.
func (p *proxy) format(path string) any {
	p.mu.Lock()
	d := p.docs[path]
	var text []byte
	if d != nil {
		text = d.text
	}
	p.mu.Unlock()
	if d == nil {
		return nil
	}
	out, err := mgo.Format(path, text, format.Source)
	if err != nil {
		return nil
	}
	if bytes.Equal(out, text) {
		return []any{}
	}
	return []any{map[string]any{"range": rng{pos{}, position(text, len(text))}, "newText": string(out)}}
}

// fromServer handles gopls's messages.
func (p *proxy) fromServer(r *reader) error {
	for {
		m, err := r.read()
		if err != nil {
			return err
		}
		method := m.method()
		id, hasID := m.id()
		switch {
		case method == "" && hasID: // a response
			p.mu.Lock()
			g := p.pending[id]
			delete(p.pending, id)
			if res, ok := m["result"]; ok && string(res) != "null" {
				m["result"] = raw(p.toMgo(decode(res), g))
			}
			p.mu.Unlock()
		case method == "window/showMessage" && generatedWarning(m["params"]):
			// gopls warns once per output that the editor edits a
			// generated file: the editor edits the .mgo file, and the
			// proxy edits the output.
			continue
		case method == "textDocument/publishDiagnostics":
			if p.diagnostics(m["params"]) {
				continue
			}
		default:
			if prm, ok := m["params"]; ok {
				p.mu.Lock()
				m["params"] = raw(p.toMgo(decode(prm), nil))
				p.mu.Unlock()
			}
		}
		if err := p.client.Write(m); err != nil {
			return err
		}
	}
}

// generatedWarning reports whether a window/showMessage of gopls is its
// warning about edits to a generated file, on a marmot gen output.
func generatedWarning(params json.RawMessage) bool {
	var p struct{ Message string }
	if json.Unmarshal(params, &p) != nil {
		return false
	}
	return strings.Contains(p.Message, mgo.Ext+".go, a generated file") || strings.Contains(p.Message, mgo.Ext+"_test.go, a generated file")
}

func decode(b json.RawMessage) any {
	var v any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	_ = d.Decode(&v)
	return v
}

// document handles the editor's notifications on a .mgo file.
func (p *proxy) document(method, path string, params json.RawMessage) {
	var v struct {
		TextDocument struct {
			Text string `json:"text"`
		} `json:"textDocument"`
		ContentChanges []struct {
			Range *rng   `json:"range"`
			Text  string `json:"text"`
		} `json:"contentChanges"`
	}
	_ = json.Unmarshal(params, &v)
	p.mu.Lock()
	d := p.docs[path]
	if d == nil {
		d = &doc{}
		p.docs[path] = d
	}
	switch method {
	case "textDocument/didOpen":
		d.text, d.open = []byte(v.TextDocument.Text), true
	case "textDocument/didChange":
		for _, c := range v.ContentChanges {
			if c.Range == nil {
				d.text = []byte(c.Text)
				continue
			}
			a, b := offset(d.text, c.Range.Start), offset(d.text, c.Range.End)
			d.text = append(append(append([]byte{}, d.text[:a]...), c.Text...), d.text[b:]...)
		}
	case "textDocument/didClose":
		d.open = false
		if src, err := os.ReadFile(path); err == nil {
			d.text = src
		}
	}
	root, err := mgo.ModuleRoot(filepath.Dir(path))
	if err != nil {
		p.mu.Unlock()
		return
	}
	p.roots[root] = true
	first := method == "textDocument/didOpen" && !p.typed[filepath.Dir(path)]
	p.mu.Unlock()
	p.regen(root)
	switch {
	case method == "textDocument/didSave":
		go p.typePass(root, false)
	case first:
		go p.typePass(root, true)
	}
}

// files returns the .mgo files of a module: the editor's text for open
// ones, the disk for the others.
func (p *proxy) files(root string) []mgo.File {
	disk, _ := mgo.ModuleFiles(root)
	seen := map[string]bool{}
	var out []mgo.File
	for _, f := range disk {
		if d := p.docs[f.Name]; d != nil && d.open {
			f.Src = d.text
		}
		seen[f.Name] = true
		out = append(out, f)
	}
	for path, d := range p.docs {
		if d.open && !seen[path] && strings.HasPrefix(path, root+string(filepath.Separator)) {
			out = append(out, mgo.File{Name: path, Src: d.text})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// regen lowers the module's .mgo files and updates gopls and the editor.
func (p *proxy) regen(root string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.regenLocked(root)
}

func (p *proxy) regenLocked(root string) {
	files := p.files(root)
	cached := func(sites []mgo.Site) (map[mgo.Site]mgo.Result, error) {
		res := map[mgo.Site]mgo.Result{}
		for _, s := range sites {
			if r, ok := p.arity[s.File+"\x00"+s.Call]; ok {
				res[s] = r
			}
		}
		return res, nil
	}
	outs, err, crash := safeGen(files, cached)
	errs, _ := err.(mgo.ErrorList)
	byFile := map[string][]mgo.Error{}
	for _, e := range errs {
		byFile[e.File] = append(byFile[e.File], e)
	}
	for _, f := range files {
		d := p.docs[f.Name]
		if d == nil {
			d = &doc{text: f.Src}
			p.docs[f.Name] = d
		}
		d.errs = byFile[f.Name]
		d.crash = crash
		d.root = root
	}
	for _, o := range outs {
		g := p.gens[o.Name]
		mgoPath := mgoMatch(files, o.Name)
		if g == nil {
			g = &gen{mgo: mgoPath, version: 1}
			p.gens[o.Name], p.byMgo[mgoPath] = g, g
			g.text, g.sm = o.Src, o.Map
			_ = p.server.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
				"textDocument": map[string]any{"uri": pathURI(o.Name), "languageId": "go", "version": g.version, "text": string(o.Src)}}})
			continue
		}
		g.sm = o.Map
		if bytes.Equal(g.text, o.Src) {
			continue
		}
		g.text = o.Src
		g.version++
		// gopls's diagnostics are for the old text: drop them until it
		// reports on this one.
		g.diags = nil
		_ = p.server.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didChange", "params": map[string]any{
			"textDocument":   map[string]any{"uri": pathURI(o.Name), "version": g.version},
			"contentChanges": []any{map[string]any{"text": string(o.Src)}}}})
	}
	for _, f := range files {
		p.publish(f.Name)
	}
}

// safeGen runs mgo.Gen. A panic in it becomes crash, the message of a
// diagnostic, and no output: the server keeps running, and gopls keeps the
// last output it has.
func safeGen(files []mgo.File, arity mgo.Arity) (outs []mgo.Output, err error, crash string) {
	defer func() {
		if r := recover(); r != nil {
			outs, err = nil, nil
			crash = fmt.Sprintf("marmot lsp: the lowering stopped with an internal error: %v. Hover and errors show the last lowering. Report this error.", r)
		}
	}()
	outs, err = mgo.Gen(files, arity)
	return outs, err, ""
}

// mgoMatch returns the .mgo file whose output is out.
func mgoMatch(files []mgo.File, out string) string {
	for _, f := range files {
		if mgo.OutputName(f.Name) == out {
			return f.Name
		}
	}
	return ""
}

// typePass asks the go command for the result counts of bare call?
// statements and the array lowering, then lowers again with them. It asks
// only for the packages with open .mgo files: every file of the module is
// lowered, but the go command loads and checks each package it is asked
// for, in every round of the array lowering. A package opened while a
// pass runs gets the next pass.
//
// With fresh, it asks only for the open packages without a pass yet (an
// open); without it, for every open package (a save changes types).
func (p *proxy) typePass(root string, fresh bool) {
	p.mu.Lock()
	if p.typing[root] != passIdle {
		if !fresh {
			p.typing[root] = passSaved
		}
		p.mu.Unlock()
		return
	}
	p.typing[root] = passRunning
	files := p.files(root)
	dirs := p.openDirs(root)
	if fresh {
		for d := range dirs {
			if p.typed[d] {
				delete(dirs, d)
			}
		}
	}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		saved := p.typing[root] == passSaved
		delete(p.typing, root)
		if saved {
			// Keep first-pass diagnostics on hold until we check the saved text.
			p.mu.Unlock()
			go p.typePass(root, false)
			return
		}
		for d := range dirs {
			if !p.typed[d] {
				// The pass ended without an answer (no sites, an error or a
				// panic): show gopls's errors as they are.
				p.typed[d] = true
				for _, f := range files {
					if filepath.Dir(f.Name) == d {
						p.publish(f.Name)
					}
				}
			}
		}
		again := false
		for d := range p.openDirs(root) {
			again = again || !p.typed[d]
		}
		p.mu.Unlock()
		if again {
			go p.typePass(root, true)
		}
	}()
	// A panic in the type pass must not stop the server: the editor keeps
	// the lowering without type answers and shows the panic on the files.
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		p.cfg.Log("type pass: panic: %v\n%s", r, debug.Stack())
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, f := range files {
			if d := p.docs[f.Name]; d != nil {
				d.passCrash = fmt.Sprintf("marmot lsp: the type pass stopped with an internal error: %v. Operators, swizzles and other code that needs types show as Go. Report this error.", r)
				p.publish(f.Name)
			}
		}
	}()
	tp := p.cfg.TypePass
	if tp == nil {
		tp = func(dir string, files []mgo.File) mgo.Arity { return mgo.PackagesArity(dir, p.cfg.Env, files) }
	}
	var all, sites []mgo.Site
	// Gen with an arity that records the sites and answers nothing.
	_, _ = mgo.Gen(files, func(s []mgo.Site) (map[mgo.Site]mgo.Result, error) { all = s; return nil, nil })
	for _, s := range all {
		if dirs[filepath.Dir(s.File)] {
			sites = append(sites, s)
		}
	}
	if len(sites) == 0 {
		return
	}
	res, err := tp(root, files)(sites)
	if err != nil {
		p.cfg.Log("type pass: %v", err)
		return
	}
	if p.beforeTypeRegen != nil {
		p.beforeTypeRegen()
	}
	// Enable diagnostics and replace the output in one critical section.
	// Until the version advances, a report for the old output still matches.
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.typing[root] == passSaved {
		return // the answers describe the earlier snapshot
	}
	for d := range dirs {
		p.typed[d] = true
	}
	for _, f := range files {
		if d := p.docs[f.Name]; d != nil {
			d.passCrash = ""
		}
	}
	for s, r := range res {
		if s.IsArrays() {
			// The array answer of a file is keyed by a hash of its text:
			// drop the answers for its older texts.
			for k := range p.arity {
				if strings.HasPrefix(k, s.File+"\x00arrays ") {
					delete(p.arity, k)
				}
			}
		}
		p.arity[s.File+"\x00"+s.Call] = r
	}
	p.regenLocked(root)
}

// openDirs returns the package directories of the open .mgo files of the
// module at root. The caller holds p.mu.
func (p *proxy) openDirs(root string) map[string]bool {
	dirs := map[string]bool{}
	for path, d := range p.docs {
		if d.open && strings.HasPrefix(path, root+string(filepath.Separator)) {
			dirs[filepath.Dir(path)] = true
		}
	}
	return dirs
}

// publish sends the diagnostics of a .mgo file: its gen errors and what
// gopls reported on its output.
func (p *proxy) publish(path string) {
	d := p.docs[path]
	if d == nil {
		return
	}
	diags := []any{}
	for _, c := range []string{d.crash, d.passCrash} {
		if c != "" {
			diags = append(diags, map[string]any{"range": rng{}, "severity": 1, "source": "marmot", "message": c})
		}
	}
	for _, e := range d.errs {
		at := position(d.text, lineColOffset(d.text, e.Line, e.Col))
		diags = append(diags, map[string]any{
			"range": rng{at, at}, "severity": 1, "code": e.Code, "source": "marmot", "message": e.Msg})
	}
	if g := p.byMgo[path]; g != nil && len(d.errs) == 0 && (d.root == "" || p.typed[filepath.Dir(path)]) {
		diags = append(diags, g.diags...)
	}
	_ = p.client.Write(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics",
		"params": map[string]any{"uri": pathURI(path), "diagnostics": diags}})
}

// lineColOffset is the byte offset of a 1-based line and byte column.
func lineColOffset(text []byte, line, col int) int {
	off := 0
	for l := 1; l < line; l++ {
		i := indexByte(text[off:], '\n')
		if i < 0 {
			return len(text)
		}
		off += i + 1
	}
	return min(off+col-1, len(text))
}

// diagnostics maps gopls's diagnostics of an output to its .mgo file. It
// reports whether the message was an output's (and was handled).
func (p *proxy) diagnostics(params json.RawMessage) bool {
	var v struct {
		URI         string `json:"uri"`
		Version     *int   `json:"version"`
		Diagnostics []any  `json:"diagnostics"`
	}
	if json.Unmarshal(params, &v) != nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	g := p.gens[uriPath(v.URI)]
	if g == nil {
		return false
	}
	if v.Version != nil && *v.Version < g.version {
		return true // a report on an older text of the output
	}
	var ds []any
	for _, d := range v.Diagnostics {
		ds = append(ds, p.toMgo(decodeAny(d), g))
	}
	g.diags = ds
	p.publish(g.mgo)
	return true
}

func decodeAny(v any) any {
	b, _ := json.Marshal(v)
	return decode(b)
}
