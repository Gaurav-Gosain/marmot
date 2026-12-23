package mgolsp

import (
	"io"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

const arraySource = "package m\n\nfunc f(a, b [4]float32) [4]float32 { return a + b }\n"

func passProxy(t *testing.T, client io.Writer) (*proxy, string, string) {
	root := t.TempDir()
	path := filepath.Join(root, "a.mgo")
	p := &proxy{
		cfg:    Config{Log: t.Logf},
		client: newOutbox(client), server: newOutbox(io.Discard),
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
