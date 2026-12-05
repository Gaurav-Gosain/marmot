package codegen

import (
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

func TestParseMarmotDirective(t *testing.T) {
	for _, c := range []struct {
		lines    []string
		fastmath []string
		targets  []string
		err      string
	}{
		{lines: []string{"//marmot:fastmath contract"}, fastmath: []string{"contract"}},
		{lines: []string{"//marmot:fastmath reassoc,contract"}, fastmath: []string{"contract", "reassoc"}},
		{lines: []string{"//marmot:fastmath reassoc contract reassoc"}, fastmath: []string{"contract", "reassoc"}},
		{lines: []string{"//marmot:target x86-64-v4 x86-64-v3"}, targets: []string{"x86-64-v3", "x86-64-v4"}},
		{lines: []string{"//marmot:target x86-64-v3", "//marmot:fastmath contract"}, fastmath: []string{"contract"}, targets: []string{"x86-64-v3"}},
		{lines: []string{"//marmot:fastmath"}, err: "usage: //marmot:fastmath contract,reassoc"},
		{lines: []string{"//marmot:fastmath fast"}, err: "unknown flag fast"},
		{lines: []string{"//marmot:target avx2"}, err: "unknown level avx2"},
		{lines: []string{"//marmot:target"}, err: "usage: //marmot:target x86-64-v3,x86-64-v4"},
	} {
		p := &Program{marmotDirs: map[*ssa.Function]*marmotDirective{}}
		fn := &ssa.Function{}
		for _, l := range c.lines {
			if !p.parseMarmotDirective(fn, l) {
				t.Fatalf("%q: not a marmot directive", l)
			}
		}
		d := p.marmotDirs[fn]
		if c.err != "" {
			if !strings.Contains(d.err, c.err) {
				t.Errorf("%q: error %q, want %q", c.lines, d.err, c.err)
			}
			continue
		}
		if d.err != "" || !slices.Equal(d.fastmath, c.fastmath) || !slices.Equal(d.targets, c.targets) {
			t.Errorf("%q: got %+v, want fastmath %v targets %v", c.lines, *d, c.fastmath, c.targets)
		}
	}
	p := &Program{marmotDirs: map[*ssa.Function]*marmotDirective{}}
	if p.parseMarmotDirective(&ssa.Function{}, "//marmot:other x") {
		t.Error("//marmot:other: taken as a marmot directive")
	}
}
