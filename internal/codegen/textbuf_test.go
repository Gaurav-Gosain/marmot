package codegen

import (
	"strings"
	"testing"
)

func TestSpilledText(t *testing.T) {
	// Keep one module live while other modules return and reuse storage.
	makeModule := func(s string) Module {
		var buf textBuf
		buf.WriteString(s)
		buf.WriteByte('!')
		text := new(Text)
		for _, c := range buf.chunks {
			text.add(c)
		}
		return Module{Text: text}
	}
	live := strings.Repeat("a", textChunk+3)
	keep := makeModule(live)
	for _, n := range []int{textChunk, 2*textChunk + 1, 0, 3} {
		s := strings.Repeat("b", n)
		m := makeModule(s)
		if m.Text.String() != s+"!" {
			t.Fatalf("wrong text for %d bytes", n)
		}
		m.Spilled("part.mlir")
		if m.Text != nil || m.Path != "part.mlir" {
			t.Fatal("the module did not switch to its file")
		}
		if keep.Text.String() != live+"!" {
			t.Fatal("storage of a live module was reused")
		}
	}
}
