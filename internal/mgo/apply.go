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

// ToGoText maps an offset of the .mgo file src to the output out as ToGo
// does, except for a name inside a span: it maps to the same name in the
// span's output. The a of a+b maps to the a of the call it lowers to, so a
// hover or a definition there asks about a, not about the call. A name the
// output does not have maps to the span's start.
func (sm SourceMap) ToGoText(src, out []byte, off int) int {
	for _, s := range sm.Spans {
		if off < s.O0 {
			break
		}
		if off < s.O1 {
			if g, ok := sameName(src, s.O0, s.O1, out, s.G0, s.G1, off); ok {
				return g
			}
			return s.G0
		}
	}
	return sm.ToGo(off)
}

// ToMgoText maps an offset of the output out to the .mgo file src as
// ToMgo does, except for a name inside a span: it maps to the same name in
// the span's source (see ToGoText).
func (sm SourceMap) ToMgoText(src, out []byte, off int) int {
	if off >= sm.Base {
		for _, s := range sm.Spans {
			if off < s.G0 {
				break
			}
			if off < s.G1 {
				if o, ok := sameName(out, s.G0, s.G1, src, s.O0, s.O1, off); ok {
					return o
				}
				return s.O0
			}
		}
	}
	return sm.ToMgo(off)
}

// sameName maps off, inside a name in a[a0:a1], to the same occurrence of
// that name in b[b0:b1]: the k-th whole-word occurrence in both, at the
// same distance from the name's start.
func sameName(a []byte, a0, a1 int, b []byte, b0, b1, off int) (int, bool) {
	if a1 > len(a) || b1 > len(b) || b0 > b1 || off >= a1 || !isNameByte(a[off]) {
		return 0, false
	}
	s, e := off, off
	for s > a0 && isNameByte(a[s-1]) {
		s--
	}
	for e < a1 && isNameByte(a[e]) {
		e++
	}
	name := a[s:e]
	if c := name[0]; c >= '0' && c <= '9' {
		return 0, false // a number
	}
	k := 0
	for i := nextName(a[:s], a0, name); i >= 0; i = nextName(a[:s], i+len(name), name) {
		k++
	}
	i := nextName(b[:b1], b0, name)
	for ; i >= 0 && k > 0; k-- {
		i = nextName(b[:b1], i+len(name), name)
	}
	if i < 0 {
		return 0, false
	}
	return i + off - s, true
}

// nextName returns the offset of the first whole-word name in t at or
// after from, or -1.
func nextName(t []byte, from int, name []byte) int {
	for from <= len(t)-len(name) {
		j := bytes.Index(t[from:], name)
		if j < 0 {
			return -1
		}
		i := from + j
		if (i == 0 || !isNameByte(t[i-1])) && (i+len(name) == len(t) || !isNameByte(t[i+len(name)])) {
			return i
		}
		from = i + 1
	}
	return -1
}

func isNameByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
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
