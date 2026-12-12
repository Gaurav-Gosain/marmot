package top

import (
	"strconv"
	"time"

	"golang.org/x/exp/trace"
)

// lanes draws the lanes pane in r: a header with the time ruler, then one
// line per row with its name and its timeline over the window.
func (m *model) lanes(r rect, win []Frame) {
	c := &m.cv
	if r.h < 2 || r.w < 24 {
		return
	}
	rows := m.rows()
	m.cursor = min(m.cursor, len(rows)-1)
	nameW := min(34, r.w/3)
	tx, tw := r.x+nameW+1, r.w-nameW-1
	m.lay.lanes, m.lay.nameW = r, nameW
	n := c.text(r.x+1, r.y, "TIMELINE", fg(cMuted).bold(), nameW)
	c.text(r.x+n+3, r.y, strconv.Itoa(m.nGroups)+" groups", fg(cFaint), nameW-n-3)
	t0, t1 := win[0].Start, win[len(win)-1].End
	sp := t1.Sub(t0)
	// The lanes start at LaneGen: the columns before it have no lane data.
	noLanes := 0
	if lg := m.snap.LaneGen; lg > win[0].Gen && sp > 0 {
		noLanes = min(int(int64(m.frame(lg).Start-t0)*int64(tw)/int64(sp)), tw)
	}
	for i := range 4 {
		if lx := tx + tw*i/4; lx >= tx+noLanes {
			c.text(lx, r.y, "+"+fmtDur(sp*time.Duration(i)/4), fg(cFaint), tw/4-2)
		}
	}
	c.textR(tx+tw, r.y, fmtDur(sp), fg(cFaint))
	if noLanes > 0 {
		c.text(tx, r.y, "no lanes before gen "+strconv.FormatInt(m.snap.LaneGen+1, 10), fg(cAmber), noLanes)
	}
	lines := r.h - 1
	if m.reveal {
		if m.cursor < m.top {
			m.top = m.cursor
		}
		if m.cursor >= m.top+lines {
			m.top = m.cursor - lines + 1
		}
		m.reveal = false
	}
	m.top = min(max(m.top, 0), max(len(rows)-lines, 0))
	shown := rows[m.top:min(len(rows), m.top+lines)]
	m.lay.rows, m.lay.top = rect{r.x, r.y + 1, r.w, len(shown)}, m.top
	m.bars(rows, m.top, len(shown), t0, t1, tw)
	sn := &m.snap
	for i, rw := range shown {
		ry := r.y + 1 + i
		ri := m.top + i
		sel := ri == m.cursor
		switch {
		case sel:
			c.tint(r.x, ry, r.w, 1, cSel)
		case m.hy == ry && m.lay.rows.has(m.hx, m.hy):
			c.tint(r.x, ry, r.w, 1, cHover)
		}
		nameSt := fg(cSub)
		if sel {
			nameSt = fg(cText).bold()
		}
		count := ""
		switch rw.lane {
		case rowAll:
			c.text(r.x+1, ry, "all goroutines", fg(cText).bold(), nameW-6)
			count = strconv.Itoa(len(rw.lanes))
		case rowGroup:
			mark := '▸'
			if m.open[rw.group] {
				mark = '▾'
			}
			c.set(r.x+1, ry, mark, fg(cMuted))
			c.text(r.x+3, ry, groupName(sn, rw.group), nameSt, nameW-8)
			count = strconv.Itoa(len(rw.lanes))
		default:
			l := rw.lane
			c.text(r.x+4, ry, "g"+strconv.FormatUint(sn.Lane.gid[l], 10), fg(cMuted), 10)
			word, wc := "exited", cFaint
			if o := sn.Lane.open[l]; o >= 0 {
				k := segCat(trace.GoState(sn.Seg.state[o]), m.rcat[sn.Seg.reason[o]])
				word, wc = catName[k], catColor[k]
			}
			c.textR(r.x+nameW-1, ry, word, fg(wc))
		}
		if count != "" {
			c.textR(r.x+nameW-1, ry, count, fg(cMuted))
		}
		if m.atSite(rw.lanes) {
			c.set(r.x+nameW, ry, '•', fg(cRed).bold())
		}
		for col := range tw {
			k := m.dom(i, col, tw)
			if k == catNone {
				if col < noLanes {
					c.set(tx+col, ry, '·', fg(cLine))
				}
				continue
			}
			g := '▆'
			if k == catSleep || k == catWait {
				g = '▂'
			}
			c.set(tx+col, ry, g, fg(catColor[k]))
		}
	}
	if free := lines - len(shown); m.lay.wide && free >= 8 {
		// Room under the rows: the sites of all goroutines.
		sy := r.y + 1 + len(shown) + 1
		c.hline(r.x+1, sy, r.w-2, '─', fg(cLineSoft))
		m.sites(r.x+1, sy+1, r.w-2, min(r.y+r.h-sy-1, 2+3*6), win, 1, blockFilter{}, true)
	}
	if len(rows) > lines {
		// A scroll thumb at the right edge of the timeline.
		th := max(1, lines*lines/len(rows))
		ty := r.y + 1 + m.top*(lines-th)/max(len(rows)-lines, 1)
		for j := range th {
			c.set(r.x+r.w-1, ty+j, '▐', fg(cFaint))
		}
	}
}

// groupName is the name of group g.
func groupName(sn *Snapshot, g uint32) string {
	if g == 0 {
		return "(runtime)"
	}
	return sn.Strs[g]
}
