package driver

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestPartModules: the groups of a split module (OUT.parts, OUT first)
// share one module number, so the prune pass takes the facts of one group
// for all of them. Other objects keep their own.
func TestPartModules(t *testing.T) {
	d := t.TempDir()
	p := func(n string) string { return filepath.Join(d, n) }
	if err := os.WriteFile(p("b.o.parts"), []byte(p("b.o")+"\n"+p("b.o.1")+"\n"+p("b.o.2")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	objs := []string{p("a.o"), p("b.o"), p("b.o.1"), p("b.o.2"), p("c.o")}
	if got, want := partModules(objs), []int{0, 1, 1, 1, 4}; !slices.Equal(got, want) {
		t.Errorf("partModules = %v, want %v", got, want)
	}
}
