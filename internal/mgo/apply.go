package mgo

import (
	"fmt"
	"sort"
)

// apply runs pass 3: the edits applied to the original bytes, after the
// header. A //line comment maps the first line of the source to line 1 of
// the .mgo file (with a column: a line directive without one leaves every
// later column unknown); the edits never add or remove a line, so every line keeps
// its number. After an edit that has more text on its line, a /*line*/
// comment restores the column of that text.
func apply(name string, src []byte, m *marked, eds []edit) []byte {
	b := base(name)
	sort.SliceStable(eds, func(i, j int) bool { return eds[i].start < eds[j].start })
	out := make([]byte, 0, len(src)+len(eds)*48+128)
	out = append(out, Header(b)...)
	out = append(out, "//line "+b+":1:1\n"...)
	last := 0
	for i, e := range eds {
		out = append(out, src[last:e.start]...)
		out = append(out, e.text...)
		last = e.end
		if i+1 < len(eds) && eds[i+1].start == e.end {
			continue // the next edit is at the same place
		}
		if e.end < len(src) && src[e.end] != '\n' {
			line, col := m.pos(e.end)
			out = append(out, fmt.Sprintf("/*line %s:%d:%d*/", b, line, col)...)
		}
	}
	return append(out, src[last:]...)
}
