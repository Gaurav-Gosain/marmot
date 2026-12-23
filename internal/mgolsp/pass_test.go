package mgolsp

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

const arraySource = "package m\n\nfunc f(a, b [4]float32) [4]float32 { return a + b }\n"

func passProxy(t *testing.T, client io.Writer) (*proxy, string, string) {
	root := t.TempDir()
	path := filepath.Join(root, "a.mgo")
	errc := make(chan error, 2)
	p := &proxy{
		cfg:    Config{Log: t.Logf},
		client: newOutbox(client, errc), server: newOutbox(io.Discard, errc),
		docs: map[string]*doc{path: {open: true, text: []byte(arraySource)}},
		gens: map[string]*gen{}, byMgo: map[string]*gen{},
		arity: map[string]mgo.Result{}, typing: map[string]passState{}, typed: map[string]bool{},
	}
	t.Cleanup(p.client.close)
	t.Cleanup(p.server.close)
	p.regen(root)
	return p, root, path
}

func TestSaveDuringFirstTypePass(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, root, path := passProxy(t, io.Discard)
		release := make(chan struct{})
		var seen []string
		p.cfg.TypePass = func(_ string, files []mgo.File) mgo.Arity {
			return func([]mgo.Site) (map[mgo.Site]mgo.Result, error) {
				seen = append(seen, string(files[0].Src))
				<-release
				return nil, nil
			}
		}
		go p.typePass(root, true)
		synctest.Wait()
		for _, edit := range []string{"// first save\n", "// last save\n"} {
			p.mu.Lock()
			p.docs[path].text = []byte(arraySource + edit)
			p.mu.Unlock()
			p.typePass(root, false)
		}
		close(release)
		synctest.Wait()
		if len(seen) != 2 || seen[0] != arraySource || seen[1] != arraySource+"// last save\n" {
			t.Fatalf("expected the initial text and the last save, got %q", seen)
		}
	})
}

func TestReportBeforeTypeRegen(t *testing.T) {
	var client bytes.Buffer
	p, root, path := passProxy(t, &client)
	p.cfg.TypePass = func(string, []mgo.File) mgo.Arity {
		return func(sites []mgo.Site) (map[mgo.Site]mgo.Result, error) {
			op := strings.Index(arraySource, "a + b")
			res := map[mgo.Site]mgo.Result{}
			for _, s := range sites {
				if s.IsArrays() {
					res[s] = mgo.Result{Arrays: true, Edits: []mgo.Edit{{Start: op, End: op + 5, Text: "add(a, b)"}}}
				}
			}
			return res, nil
		}
	}
	report := func(version int, msg string) {
		if !p.diagnostics(raw(map[string]any{
			"uri": pathURI(mgo.OutputName(path)), "version": version,
			"diagnostics": []any{map[string]any{"range": rng{pos{2, 44}, pos{2, 45}}, "message": msg}},
		})) {
			t.Fatal("proxy did not handle the generated file")
		}
	}
	// Version 1 still matches here. The version check alone cannot reject it.
	injected := false
	p.beforeTypeRegen = func() { report(1, "old operator error"); injected = true }
	p.typePass(root, true)
	if g := p.byMgo[path]; !injected || g.version != 2 || len(g.diags) != 0 {
		t.Fatal("regeneration did not replace the old output and clear its reports")
	}
	report(2, "current report")
	if err := p.client.flush(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(client.String(), "old operator error") || !strings.Contains(client.String(), "current report") {
		t.Fatalf("expected only the current report, got %s", client.String())
	}
}
