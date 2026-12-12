package top

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func click(m *model, x, y int) {
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	m.draw()
}

// The mouse acts on what the last frame drew: the strip moves and spans
// the window, a lane row selects and opens, the wheel scrolls, and a site
// selects.
func TestMouse(t *testing.T) {
	for _, s := range sizes {
		m := frameModel(t, s[0], s[1])
		m.draw()
		cm, st := m.lay.stripCols, m.lay.strip
		if cm.n < 3 {
			t.Fatalf("%dx%d: %d generations in the strip", s[0], s[1], cm.n)
		}
		// A click moves the end of the window there, keeping its width.
		click(m, cm.x(cm.g0+1), st.y)
		if m.cur() != cm.g0+1 || m.follow {
			t.Errorf("%dx%d: click on gen %d: window ends at %d, follow %v", s[0], s[1], cm.g0+1, m.cur(), m.follow)
		}
		// A drag spans the window.
		m.Update(tea.MouseClickMsg{X: cm.x(cm.g0), Y: st.y, Button: tea.MouseLeft})
		m.Update(tea.MouseMotionMsg{X: cm.x(cm.g0 + 2), Y: st.y})
		m.Update(tea.MouseReleaseMsg{X: cm.x(cm.g0 + 2), Y: st.y})
		m.draw()
		if w := m.window(); len(w) != 3 || w[0].Gen != cm.g0 {
			t.Errorf("%dx%d: drag over gens %d..%d: window of %d from %d", s[0], s[1], cm.g0, cm.g0+2, len(w), w[0].Gen)
		}
		// The wheel over the strip moves the window by one.
		end := m.cur()
		m.Update(tea.MouseWheelMsg{X: st.x + 1, Y: st.y, Button: tea.MouseWheelUp})
		if m.cur() != end-1 {
			t.Errorf("%dx%d: wheel up on the strip: end %d, want %d", s[0], s[1], m.cur(), end-1)
		}
		m.draw()
		// A click on a row selects it; a second click opens its group.
		rows := m.lay.rows
		click(m, rows.x+10, rows.y+1)
		if m.cursor != m.lay.top+1 {
			t.Errorf("%dx%d: click on row %d: cursor %d", s[0], s[1], m.lay.top+1, m.cursor)
		}
		n := len(m.rows())
		click(m, rows.x+10, rows.y+1)
		if len(m.rows()) <= n {
			t.Errorf("%dx%d: second click on a group row: %d rows, had %d", s[0], s[1], len(m.rows()), n)
		}
		// The wheel over the lanes scrolls them when they overflow.
		for range 4 {
			m.Update(tea.MouseWheelMsg{X: rows.x + 10, Y: rows.y, Button: tea.MouseWheelDown})
			m.draw()
		}
		if len(m.rows()) > m.lay.rows.h && m.lay.top == 0 {
			t.Errorf("%dx%d: wheel down over %d rows in %d lines did not scroll", s[0], s[1], len(m.rows()), m.lay.rows.h)
		}
	}
}

// A click on a blocking site selects it and marks the lanes that blocked
// there; a second click clears it.
func TestMouseSite(t *testing.T) {
	m := frameModel(t, 200, 55)
	m.draw()
	if m.lay.nSites == 0 {
		t.Fatal("no blocking site drawn for main.worker")
	}
	r := m.lay.sites[0]
	click(m, r.x+2, r.y)
	if !m.siteOn || m.site != m.lay.siteKey[0] || len(m.siteGids) == 0 {
		t.Fatalf("site click: on %v, %d goroutines marked", m.siteOn, len(m.siteGids))
	}
	click(m, r.x+2, r.y)
	if m.siteOn {
		t.Error("a second click left the site selected")
	}
}

// Every screen size draws without a panic and fills the screen exactly,
// with the mouse over each part: layouts must clip at any size.
func TestDrawSizes(t *testing.T) {
	m := frameModel(t, 100, 30)
	for w := 1; w <= 220; w += 7 {
		for h := 1; h <= 60; h += 3 {
			m.w, m.h = w, h
			m.draw()
			for _, p := range [][2]int{{w / 2, h / 2}, {w - 1, h - 1}, {3, 8}, {w / 3, 12}} {
				m.Update(tea.MouseMotionMsg{X: p[0], Y: p[1]})
				m.Update(tea.MouseClickMsg{X: p[0], Y: p[1], Button: tea.MouseLeft})
				m.Update(tea.MouseReleaseMsg{X: p[0], Y: p[1]})
				m.draw()
			}
			if got := len(m.cv.ch); got != w*h {
				t.Fatalf("%dx%d: %d cells", w, h, got)
			}
		}
	}
}

// Every kept generation has a column: one each when they fit, buckets
// when they do not, and a column maps back to its own generations.
func TestPlaceCols(t *testing.T) {
	for _, c := range []struct{ n, w, wantCols, wantPer int }{{6, 140, 6, 1}, {45, 140, 45, 1}, {45, 20, 15, 3}, {480, 100, 96, 5}, {1, 10, 1, 1}} {
		m := newModel(NewStore(1, 1), "t")
		m.snap.Frames = make([]Frame, c.n)
		for i := range m.snap.Frames {
			m.snap.Frames[i].Gen = int64(i)
		}
		cm := m.placeCols(0, c.w, 8, true)
		if cm.n != c.wantCols || cm.per != c.wantPer {
			t.Errorf("%d gens in %d cells: %d columns of %d, want %d of %d", c.n, c.w, cm.n, cm.per, c.wantCols, c.wantPer)
		}
		if cm.n*cm.pitch > c.w {
			t.Errorf("%d gens in %d cells: %d columns at pitch %d overflow", c.n, c.w, cm.n, cm.pitch)
		}
		if _, last := cm.span(cm.n - 1); last != int64(c.n-1) {
			t.Errorf("%d gens in %d cells: the last column ends at gen %d", c.n, c.w, last)
		}
		for g := range int64(c.n) {
			if a, b := cm.span((cm.x(g) - cm.x0) / cm.pitch); g < a || g > b {
				t.Fatalf("%d gens in %d cells: gen %d maps to a column of gens %d..%d", c.n, c.w, g, a, b)
			}
		}
	}
}

// The readout shows the last complete generation by default, and labels
// the generation in progress when the pointer is on it.
func TestReadoutOpenGen(t *testing.T) {
	m := newModel(load(t, 1000, 1<<20), "t")
	m.Update(tickMsg{})
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 55})
	if !m.snap.Open {
		t.Fatal("the fixture snapshot has no generation in progress")
	}
	n := len(m.snap.Frames)
	m.draw()
	scr := string(m.cv.plain())
	if want := "gen " + strconv.Itoa(n-1) + "  ·"; !strings.Contains(scr, want) || !strings.Contains(scr, "last complete generation") {
		t.Errorf("default readout: want %q and \"last complete generation\"", want)
	}
	cm := m.lay.stripCols
	m.hx, m.hy = cm.x(m.lastGen()), m.lay.strip.y
	m.draw()
	if scr = string(m.cv.plain()); !strings.Contains(scr, "gen "+strconv.Itoa(n)+" (open)") {
		t.Errorf("pointer on gen %d: the readout does not say (open)", n)
	}
}

// Drawing a frame allocates a fixed small amount, not per cell or per
// segment: a hover over a cached frame and a fresh snapshot both stay
// under the bound.
func TestDrawAllocs(t *testing.T) {
	m := frameModel(t, 200, 55)
	m.draw()
	m.cv.ansi()
	hover := testing.AllocsPerRun(20, func() {
		m.hx, m.hy = m.lay.rows.x+5, m.lay.rows.y+2
		m.draw()
		m.cv.ansi()
	})
	fresh := testing.AllocsPerRun(20, func() {
		m.seq++ // a new snapshot: rows, bars and sites rebuild
		m.draw()
		m.cv.ansi()
	})
	if hover > 80 || fresh > 120 {
		t.Errorf("allocations per frame: %.0f on hover (max 80), %.0f on a new snapshot (max 120)", hover, fresh)
	}
	t.Logf("allocations per frame: %.0f on hover, %.0f on a new snapshot", hover, fresh)
}
