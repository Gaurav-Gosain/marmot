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
// hover or a definition there asks about a, not about the call. A swizzle
// maps by its receiver position before name matching. Any other offset
// maps to the span's start.
func (sm SourceMap) ToGoText(src, out []byte, off int) int {
	for _, s := range sm.Spans {
		if off < s.O0 {
			break
		}
		if off < s.O1 {
			if g, ok := swizzleGo(src, s.O0, s.O1, out, s.G0, s.G1, off); ok {
				return g
			}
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
	return sm.toMgoText(src, out, off, false)
}

// ToMgoRange maps a half-open output range. Its exclusive end belongs
// to the preceding name, even when the following punctuation is generated.
func (sm SourceMap) ToMgoRange(src, out []byte, start, end int) (int, int) {
	a := sm.ToMgoText(src, out, start)
	if end <= start {
		return a, a
	}
	return a, max(a, sm.toMgoText(src, out, end, true))
}

func (sm SourceMap) toMgoText(src, out []byte, off int, end bool) int {
	if off >= sm.Base {
		for _, s := range sm.Spans {
			if off < s.G0 {
				break
			}
			if end && off > s.G0 && off <= s.G1 {
				if o, ok := sameName(out, s.G0, s.G1, src, s.O0, s.O1, off-1); ok {
					return o + 1
				}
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

// swizzleGo maps a selector to the literal type or indexed receiver that
// replaces it. Match the receiver at its position among the operands. The
// selector itself may also occur as an unrelated name in the output.
func swizzleGo(src []byte, s0, s1 int, out []byte, g0, g1, off int) (int, bool) {
	if s1 > len(src) || g1 > len(out) || g0 > g1 || off >= s1 || !isNameByte(src[off]) {
		return 0, false
	}
	ns := off
	for ns > s0 && isNameByte(src[ns-1]) {
		ns--
	}
	if ns <= s0 || src[ns-1] != '.' {
		return 0, false
	}
	ne := off + 1
	for ne < s1 && isNameByte(src[ne]) {
		ne++
	}
	if swizzleIndices(string(src[ns:ne]), 4) == nil {
		return 0, false
	}
	be := ns - 1
	bs := be
	for bs > s0 && isNameByte(src[bs-1]) {
		bs--
	}
	base := src[bs:be]
	if len(base) == 0 || base[0] >= '0' && base[0] <= '9' {
		return 0, false
	}
	// Each operand occurs once in the first component. In xyz.xyz +
	// xyz.zyx the selector between the two receivers is not an operand.
	i := nextName(out[:g1], g0, base)
	for p := nextName(src[:bs], s0, base); p >= 0 && i >= 0; p = nextName(src[:bs], p+len(base), base) {
		if p == s0 || src[p-1] != '.' {
			i = nextName(out[:g1], i+len(base), base)
		}
	}
	if i < 0 || i+len(base) >= g1 || out[i+len(base)] != '[' {
		return 0, false
	}
	j := i
	for j > g0 && out[j-1] == ' ' {
		j--
	}
	if j > g0 && out[j-1] == '{' {
		e := j - 1
		for e > g0 && out[e-1] == ' ' {
			e--
		}
		t := e
		for t > g0 && isNameByte(out[t-1]) {
			t--
		}
		if t < e {
			return t, true
		}
	}
	return i, true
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
