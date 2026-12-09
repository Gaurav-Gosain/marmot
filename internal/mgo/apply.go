package mgo

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
)

// apply runs pass 3: the edits applied to the original bytes, after the
// header. A //line comment maps the first line of the source to line 1 of
// the .mgo file (with a column: a line directive without one leaves every
// later column unknown); the edits never add or remove a line, so every line keeps
// its number. After an edit that has more text on its line, a /*line*/
// comment restores the column of that text.
func apply(name string, src []byte, m *marked, eds []edit) ([]byte, SourceMap) {
	var sm SourceMap
	b := base(name)
	// By offset; at one offset an insertion goes before a replacement
	// (a comma after a variant name, with text inserted after the name).
	sort.SliceStable(eds, func(i, j int) bool {
		if eds[i].start != eds[j].start {
			return eds[i].start < eds[j].start
		}
		return eds[i].end == eds[i].start && eds[j].end != eds[j].start
	})
	out := make([]byte, 0, len(src)+len(eds)*48+128)
	out = append(out, Header(b)...)
	out = append(out, "//line "+b+":1:1\n"...)
	sm.Base = len(out)
	last := 0
	for i, e := range eds {
		out = append(out, src[last:e.start]...)
		g := len(out)
		out = append(out, e.text...)
		// A removed line break is put back, so every later line keeps
		// its number (a case pattern written over several lines).
		// An edit text with line breaks of its own (an array lowering
		// over several lines) needs fewer.
		for range bytes.Count(src[e.start:e.end], []byte("\n")) - strings.Count(e.text, "\n") {
			out = append(out, '\n')
		}
		last = e.end
		if i+1 >= len(eds) || eds[i+1].start != e.end { // else the next edit is at the same place
			if e.end < len(src) && src[e.end] != '\n' {
				line, col := m.pos(e.end)
				out = append(out, fmt.Sprintf("/*line %s:%d:%d*/", b, line, col)...)
			}
		}
		sm.Spans = append(sm.Spans, Span{e.start, e.end, g, len(out)})
	}
	return append(out, src[last:]...), sm
}

// SourceMap maps offsets between a .mgo file and its output. Outside the
// spans, which are sorted, an offset moves by the difference of the span
// before it; inside a span it maps to the span's start.
type SourceMap struct {
	Base  int    // offset in the output of the first byte of the source
	Spans []Span // one per edit, in original and output offsets
}

// Span is one edit: the original bytes [O0, O1) became output [G0, G1).
type Span struct{ O0, O1, G0, G1 int }

// ToGo maps an offset of the .mgo file to the output.
func (sm SourceMap) ToGo(off int) int {
	g, o := sm.Base, 0
	for _, s := range sm.Spans {
		if off < s.O0 {
			break
		}
		if off < s.O1 {
			return s.G0
		}
		g, o = s.G1, s.O1
	}
	return g + off - o
}

// ToMgo maps an offset of the output to the .mgo file.
func (sm SourceMap) ToMgo(off int) int {
	if off < sm.Base {
		return 0
	}
	g, o := sm.Base, 0
	for _, s := range sm.Spans {
		if off < s.G0 {
			break
		}
		if off < s.G1 {
			return s.O0
		}
		g, o = s.G1, s.O1
	}
	return o + off - g
}
