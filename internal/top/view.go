package top

import (
	"fmt"
	"strconv"
	"time"
)

type rect struct{ x, y, w, h int }

func (r rect) has(x, y int) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

// colMap places generations in columns: column i holds generations
// g0+i*per up to per of them (no later than last), at x0+i*pitch, barW
// cells wide, for n columns.
type colMap struct {
	x0, pitch, barW, n, per int
	g0, last                int64
}

// span is the first and last generation of column i.
func (cm colMap) span(i int) (int64, int64) {
	g := cm.g0 + int64(i*cm.per)
	return g, min(g+int64(cm.per)-1, cm.last)
}

// gen is the last generation of the column under x, clamped to the
// columns shown.
func (cm colMap) gen(x int) int64 {
	i := 0
	if x > cm.x0 {
		i = (x - cm.x0) / max(cm.pitch, 1)
	}
	_, g := cm.span(min(i, max(cm.n-1, 0)))
	return g
}

// x is the first cell of the column of generation g, clamped to the
// columns shown.
func (cm colMap) x(g int64) int {
	i := min(max(g-cm.g0, 0)/int64(max(cm.per, 1)), int64(max(cm.n-1, 0)))
	return cm.x0 + int(i)*cm.pitch
}

const maxSites = 12

// maxSiteRects is room for the sites of the detail pane and of the
// window-wide list.
const maxSiteRects = 2 * maxSites

// layout is where the last frame drew each part, for the mouse.
type layout struct {
	wide                bool
	hist, strip         rect
	histCols, stripCols colMap
	lanes               rect // the lanes pane, header included
	rows                rect // the lane rows shown, one per line
	top                 int  // the row on the first line
	nameW               int
	detail              rect
	sites               [maxSiteRects]rect
	siteKey             [maxSiteRects]uint64
	nSites              int
}

// draw draws the screen into the canvas.
func (m *model) draw() {
	c := &m.cv
	c.reset(m.w, m.h, cInk)
	m.lay = layout{}
	if len(m.snap.Frames) == 0 {
		c.text(3, 1, "marmot", fg(cAccentHi).bold(), m.w-6)
		c.text(10, 1, "/ top  "+m.title, fg(cSub), m.w-13)
		msg := "Waiting for the first generation of the trace."
		if m.snap.Ended && m.snap.Err != nil {
			msg = "error: " + m.snap.Err.Error()
		}
		c.text(3, 3, msg, fg(cMuted), m.w-6)
		return
	}
	win := m.window()
	m.gcs = 0
	for i := range win {
		m.gcs += win[i].GCs
	}
	m.p99, m.stwMax, m.stw = stwP99(win, m.stw[:0])
	m.markSite(win)
	m.lay.wide = m.w >= 150 && m.h >= 40
	foot := m.h - 1
	y := 3
	if m.lay.wide {
		m.header(win)
		y = 7
	} else {
		m.headerCompact(win)
	}
	y += m.strip(y, win) + 1
	if m.lay.wide {
		lw := m.w * 63 / 100
		m.lanes(rect{2, y, lw - 2, foot - 1 - y}, win)
		m.detail(rect{lw + 1, y, m.w - 3 - lw, foot - 1 - y}, win)
	} else {
		dh := min(9, max((foot-y)/2, 4))
		m.lanes(rect{1, y, m.w - 2, foot - dh - 1 - y}, win)
		m.detail(rect{1, foot - dh, m.w - 2, dh}, win)
	}
	m.footer(foot)
}

// state is the word for the state of the view, and its colour.
func (m *model) state() (string, rgb) {
	switch {
	case m.snap.Ended && m.snap.Err != nil:
		return "error: " + m.snap.Err.Error(), cRed
	case m.paused:
		return "paused", cAmber
	case !m.follow:
		return "held", cAmber
	case m.snap.Ended:
		return "ended", cMuted
	}
	return "live", cGreen
}

func span(win []Frame) time.Duration { return win[len(win)-1].End.Sub(win[0].Start) }

// sep draws parts from x on row y with faint dots between them, and
// returns the column after the last.
func (m *model) sep(x, y, maxX int, parts ...string) int {
	c := &m.cv
	for i, p := range parts {
		if i > 0 {
			x += c.text(x, y, "  ·  ", fg(cFaint), maxX-x)
		}
		st := fg(cSub)
		if i == 0 {
			st = fg(cText)
		}
		x += c.text(x, y, p, st, maxX-x)
	}
	return x
}

// header draws the wide header: the wordmark, the trace and the window,
// the heap histogram at the right, and the pills.
func (m *model) header(win []Frame) {
	c := &m.cv
	x := 3
	ix := x + drawWordmark(c, x, 1, "marmot") + 3
	right := m.w - 3
	st, sc := m.state()
	c.text(ix, 1, "TRACE VIEWER", fg(cMuted).bold(), 20)
	nx := m.sep(ix, 2, right, m.title, strconv.FormatInt(m.lastGen()+1, 10)+" generations", commaInt(m.snap.Events)+" events")
	_ = nx
	n := c.text(ix, 3, "/ ", fg(cFaint), 2)
	w0, w1 := win[0].Gen+1, win[len(win)-1].Gen+1
	m.sep(ix+n, 3, right, fmt.Sprintf("window gen %d–%d", w0, w1), fmtDur(span(win)))
	// The heap histogram.
	hw := min(72, right-ix-48)
	if hw >= 16 {
		hx := right - hw
		cm := m.placeCols(hx, hw, 8, false)
		m.lay.hist, m.lay.histCols = rect{hx, 1, hw, 4}, cm
		m.bars3(cm, 1, 3, mHeap, cAccent, true, win)
		peak := uint64(0)
		for g := cm.g0; g <= cm.last; g++ {
			peak = max(peak, m.frame(g).Heap)
		}
		// The labels span at least 40 cells, into the empty part of the
		// histogram when the bars are few.
		used := cm.n * cm.pitch
		lx := max(hx, right-max(used, 40))
		lw := right - lx
		left := "gen " + strconv.FormatInt(cm.g0+1, 10)
		end, endSt := "gen "+strconv.FormatInt(cm.last+1, 10), fg(cFaint)
		if m.follow && !m.snap.Ended {
			end, endSt = "now", fg(cGreen)
		}
		mid := "heap  ·  peak " + fmtBytes(peak)
		if len(left)+len([]rune(mid))+len(end)+4 <= lw {
			c.text(lx, 4, left, fg(cFaint), lw)
			c.textR(right, 4, end, endSt)
		}
		n := len([]rune(mid))
		c.text(lx+(lw-n)/2, 4, mid, fg(cMuted), lw)
	}
	m.pills(x, 5, right-len(st)-4, win)
	c.textR(right, 5, "● "+st, fg(sc).bold())
}

// headerCompact draws the one-line header and the pills.
func (m *model) headerCompact(win []Frame) {
	c := &m.cv
	right := m.w - 2
	x := 2 + c.text(2, 0, "marmot", fg(cAccentHi).bold(), 6)
	x += c.text(x, 0, " / ", fg(cFaint), 3)
	x += c.text(x, 0, "top", fg(cSub), 3)
	st, sc := m.state()
	m.sep(x+3, 0, right-len(st)-4, m.title, fmt.Sprintf("gen %d–%d", win[0].Gen+1, win[len(win)-1].Gen+1), fmtDur(span(win)))
	c.textR(right, 0, "● "+st, fg(sc).bold())
	m.pills(2, 1, right, win)
}

type pill struct {
	num, label string
	col        rgb
}

// pills draws the live numbers of the window as chips from x on row y.
func (m *model) pills(x, y, maxX int, win []Frame) {
	c := &m.cv
	last := &win[len(win)-1]
	gcs, p99, mx := m.gcs, m.p99, m.stwMax
	ps := [...]pill{
		{strconv.Itoa(int(last.Goroutines)), "goroutines", cAccentHi},
		{strconv.Itoa(int(last.Running)), "running", cGreen},
		{fmtBytes(last.Heap), "heap of " + fmtBytes(last.Goal), cBlue},
		{strconv.Itoa(int(gcs)), "GC cycles", cAmber},
		{fmtDur(p99), "STW p99  ·  max " + fmtDur(mx), cRed},
	}
	for _, p := range ps {
		w := len([]rune(p.num)) + len([]rune(p.label)) + 4
		if x+w > maxX {
			break
		}
		bg := lerp(p.col, cInk, 0.84)
		c.fill(x, y, w, 1, bg)
		n := c.text(x+1, y, p.num, fg(p.col).bold(), w)
		c.text(x+2+n, y, p.label, fg(cSub), w)
		x += w + 2
	}
}

// frame is the frame of absolute generation g.
func (m *model) frame(g int64) *Frame {
	i := min(max(g-m.snap.Dropped, 0), int64(len(m.snap.Frames)-1))
	return &m.snap.Frames[i]
}

type footKey struct{ key, label string }

var footKeys = [...]footKey{
	{"← →", "move"}, {"↑ ↓", "select"}, {"enter", "open"}, {"f", "follow"},
	{"space", "pause"}, {"H L", "width"}, {"esc", "clear"}, {"q", "quit"},
}

// footer draws the key chips and the position of the cursor.
func (m *model) footer(y int) {
	c := &m.cv
	c.fill(0, y, m.w, 1, cPanel)
	pos := fmt.Sprintf("%d / %d", m.cursor+1, len(m.rows()))
	right := m.w - 2 - len(pos)
	c.text(right, y, pos, fg(cMuted), len(pos))
	x := 2
	last := footKeys[len(footKeys)-1]
	for i, k := range footKeys {
		kw := len([]rune(k.key)) + 2
		end := x + kw + 1 + len(k.label)
		if i < len(footKeys)-1 {
			end += 3 + len([]rune(last.key)) + 3 + len(last.label) // keep room for quit
		}
		if end > right-2 {
			continue
		}
		c.fill(x, y, kw, 1, cAccentLo)
		c.text(x+1, y, k.key, fg(cAccentHi).bold(), kw)
		x += kw + 1
		x += c.text(x, y, k.label, fg(cSub), len(k.label)) + 3
	}
}
