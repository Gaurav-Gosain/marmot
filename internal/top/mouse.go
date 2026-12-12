package top

import tea "charm.land/bubbletea/v2"

// mouse applies one mouse event. The hit areas are the ones the last
// frame drew (model.lay), so a click lands on what the eye sees.
func (m *model) mouse(msg tea.MouseMsg) {
	ms := msg.Mouse()
	switch msg.(type) {
	case tea.MouseClickMsg:
		if ms.Button == tea.MouseLeft {
			m.press(ms.X, ms.Y)
		}
	case tea.MouseReleaseMsg:
		m.drag.on = false
	case tea.MouseMotionMsg:
		m.hx, m.hy = ms.X, ms.Y
		if m.drag.on {
			m.dragTo(ms.X)
		}
	case tea.MouseWheelMsg:
		d := 1
		if ms.Button == tea.MouseWheelUp || ms.Button == tea.MouseWheelLeft {
			d = -1
		}
		m.wheel(ms.X, ms.Y, d, ms.Mod&tea.ModShift != 0)
	}
}

// press is a left click at x, y: on the strip or the histogram it moves
// the window there and starts a drag, on a lane row it selects the row
// (and opens or closes a group clicked again or on its mark), on a site
// it selects the site.
func (m *model) press(x, y int) {
	l := &m.lay
	for i := range l.nSites {
		if l.sites[i].has(x, y) {
			k := l.siteKey[i]
			m.siteOn = !(m.siteOn && m.site == k)
			m.site = k
			return
		}
	}
	switch {
	case l.strip.has(x, y):
		m.startDrag(l.stripCols, x)
	case l.hist.has(x, y):
		m.startDrag(l.histCols, x)
	case l.rows.has(x, y):
		rows := m.rows()
		ri := l.top + y - l.rows.y
		if ri >= len(rows) {
			return
		}
		r := rows[ri]
		toggle := r.lane == rowGroup && (ri == m.cursor || x <= l.rows.x+2)
		m.cursor = ri
		if toggle {
			m.toggle(r.group)
		}
	}
}

// startDrag moves the window to end at the generation under x, keeping
// its width, and anchors a drag there.
func (m *model) startDrag(cm colMap, x int) {
	g := cm.gen(x)
	m.drag.on, m.drag.anchor, m.drag.cols = true, g, cm
	m.setEnd(g)
}

// dragTo spans the window from the drag's anchor to the generation under x.
func (m *model) dragTo(x int) {
	g, a := m.drag.cols.gen(x), m.drag.anchor
	if g == a {
		return
	}
	m.width = int(max(g, a)-min(g, a)) + 1
	m.wset = true
	m.setEnd(max(g, a))
}

// wheel scrolls by d notches at x, y: over the strip or the histogram it
// moves the window, or with shift widens it; over the lanes it scrolls
// the rows.
func (m *model) wheel(x, y, d int, shift bool) {
	l := &m.lay
	switch {
	case l.strip.has(x, y) || l.hist.has(x, y):
		if shift {
			m.width = max(1, m.width-d)
			m.wset = true
		} else {
			m.setEnd(m.cur() + int64(d))
		}
	case l.lanes.has(x, y):
		m.top = max(0, m.top+3*d)
	}
}
