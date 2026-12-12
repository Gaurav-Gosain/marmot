package top

import (
	"fmt"
	"strconv"
)

// A metric is one value per generation for the strip.
type metric uint8

const (
	mHeap metric = iota
	mGoroutines
	mGCs
	mSTW
)

func (k metric) of(f *Frame) float64 {
	switch k {
	case mHeap:
		return float64(f.Heap)
	case mGoroutines:
		return float64(f.Goroutines)
	case mGCs:
		return float64(f.GCs)
	}
	return float64(f.STWMax)
}

type series struct {
	k     metric
	rows  int
	label string
	color rgb
}

var (
	wideSeries   = [...]series{{mGoroutines, 2, "GOROUTINES", cAccentHi}, {mGCs, 1, "GC", cAmber}, {mSTW, 1, "STW", cRed}}
	narrowSeries = [...]series{{mHeap, 1, "HEAP", cBlue}, {mGoroutines, 1, "GOROUTINES", cAccentHi}, {mGCs, 1, "GC", cAmber}}
)

// placeCols places every kept generation in w columns from x: as wide as
// maxPitch cells each when they are few, one column each when they fit,
// and buckets of several generations when they do not.
func (m *model) placeCols(x, w, maxPitch int, left bool) colMap {
	n := max(len(m.snap.Frames), 1)
	w = max(w, 1)
	per := (n + w - 1) / w
	cols := (n + per - 1) / per
	pitch := min(max(w/cols, 1), maxPitch)
	x0 := x + w - cols*pitch
	if left {
		x0 = x
	}
	return colMap{x0: x0, pitch: pitch, barW: max(pitch-1, 1), n: cols, per: per, g0: m.snap.Dropped, last: m.lastGen()}
}

// colVal is metric k of column i of cm: the largest of its generations,
// or for GC cycles their sum.
func (m *model) colVal(cm colMap, i int, k metric) float64 {
	g0, g1 := cm.span(i)
	v := 0.0
	for g := g0; g <= g1; g++ {
		f := k.of(m.frame(g))
		if k == mGCs {
			v += f
		} else {
			v = max(v, f)
		}
	}
	return v
}

var blocks = [9]rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// bars3 draws metric k of the columns of cm as bars rows tall from row y:
// bright in the window, over a tinted band, and dim outside it. grad
// colours a bar by its height, as the histogram does.
func (m *model) bars3(cm colMap, y, rows int, k metric, col rgb, grad bool, win []Frame) {
	c := &m.cv
	w0, w1 := win[0].Gen, win[len(win)-1].Gen
	peak := 0.0
	for i := range cm.n {
		peak = max(peak, m.colVal(cm, i, k))
	}
	levels := rows * 8
	if !grad {
		levels -= 2 // a gap above the tallest bar parts the series
	}
	xa, xb := cm.x(w0), cm.x(w1)+cm.barW
	c.tint(xa, y, xb-xa, rows, cBand)
	live := m.follow && !m.snap.Ended
	for i := range cm.n {
		g0, g1 := cm.span(i)
		v := m.colVal(cm, i, k)
		h := 0
		if v > 0 && peak > 0 {
			h = max(1, int(v/peak*float64(levels)+0.5))
		}
		bc := col
		if grad {
			t := float64(h) / float64(levels)
			bc = lerp(lerp(cAccentLo, cAccent, t*1.6), cPink, max(0, t-0.6)*2)
			if live && g1 == m.lastGen() {
				bc = cGreen
			}
		}
		if g1 < w0 || g0 > w1 {
			bc = dim(bc)
		}
		x := cm.x0 + i*cm.pitch
		for r := range rows {
			lv := h - (rows-1-r)*8
			switch {
			case lv > 0:
				c.hline(x, y+r, cm.barW, blocks[min(lv, 8)], fg(bc))
			case r == rows-1:
				c.hline(x, y+r, cm.barW, '▁', fg(cLine))
			}
		}
	}
}

// strip draws the series per generation with the window marked, and an
// axis row under them. It returns the rows it used.
func (m *model) strip(y int, win []Frame) int {
	c := &m.cv
	ss := narrowSeries[:]
	valW, lx := 24, 2
	if m.lay.wide {
		ss, valW, lx = wideSeries[:], 34, 3
	}
	labelW := 12
	bx := lx + labelW
	bw := m.w - lx - valW - 2 - bx
	right := m.w - lx
	if bw < 8 {
		return 0
	}
	cm := m.placeCols(bx, bw, 8, true)
	yy := y
	for _, s := range ss {
		c.text(lx, yy+s.rows-1, s.label, fg(cMuted).bold(), labelW-1)
		m.bars3(cm, yy, s.rows, s.k, s.color, false, win)
		yy += s.rows
	}
	m.lay.strip, m.lay.stripCols = rect{bx, y, bw, yy - y + 1}, cm
	m.axis(cm, yy, win)
	m.readout(right, y, win)
	return yy - y + 1
}

// isOpen reports whether f is the generation in progress.
func (m *model) isOpen(f *Frame) bool { return m.snap.Open && f.Gen == m.lastGen() }

// readout draws, right-aligned at right from row y, the numbers of the
// generation under the pointer, or of the last one in the window.
func (m *model) readout(right, y int, win []Frame) {
	c := &m.cv
	f, what := &win[len(win)-1], "window end"
	if m.isOpen(f) && len(win) > 1 {
		// The generation in progress is partial: show the last complete one.
		f, what = &win[len(win)-2], "last complete generation"
	}
	switch {
	case m.lay.strip.has(m.hx, m.hy):
		f, what = m.frame(m.lay.stripCols.gen(m.hx)), "under the pointer"
	case m.lay.hist.has(m.hx, m.hy):
		f, what = m.frame(m.lay.histCols.gen(m.hx)), "under the pointer"
	}
	gen, end := "gen "+strconv.FormatInt(f.Gen+1, 10), f.End
	if m.isOpen(f) {
		gen, end = gen+" (open)", max(end, m.snap.Last)
	}
	wall := fmtDur(end.Sub(f.Start))
	pair := func(y int, val, sub string) {
		n := c.textR(right, y, sub, fg(cMuted))
		c.textR(right-n, y, val, fg(cText).bold())
	}
	pair(y, gen, "  ·  "+wall)
	if m.lay.wide {
		pair(y+1, fmtBytes(f.Heap), " heap of "+fmtBytes(f.Goal))
		pair(y+2, strconv.Itoa(int(f.Goroutines)), " goroutines  ·  "+strconv.Itoa(int(f.Running))+" running")
		pair(y+3, strconv.Itoa(int(f.GCs)), " GC  ·  STW max "+fmtDur(f.STWMax))
		c.textR(right, y+4, what, fg(cFaint))
		return
	}
	pair(y+1, fmtBytes(f.Heap), " of "+fmtBytes(f.Goal))
	pair(y+2, strconv.Itoa(int(f.Goroutines)), " goroutines  ·  "+strconv.Itoa(int(f.GCs))+" GC")
	c.textR(right, y+3, what, fg(cFaint))
}

// axis draws the bracket under the window with its size, and at the
// right the values of the generation under the pointer.
func (m *model) axis(cm colMap, y int, win []Frame) {
	c := &m.cv
	if lg := m.snap.LaneGen; lg > cm.g0 {
		// Lanes and blocks start here: older generations keep only their numbers.
		c.set(cm.x(lg), y, '╵', fg(cMuted))
	}
	w0, w1 := win[0].Gen, win[len(win)-1].Gen
	xa, xb := cm.x(w0), cm.x(w1)+cm.barW-1
	ac := fg(cAccentHi)
	if xb > xa {
		c.set(xa, y, '╰', ac)
		c.hline(xa+1, y, xb-xa-1, '─', ac)
		c.set(xb, y, '╯', ac)
	} else {
		c.set(xa, y, '┴', ac)
	}
	label := fmt.Sprintf(" %d gen  ·  %s ", len(win), fmtDur(span(win)))
	switch n := len([]rune(label)); {
	case xb-xa-1 >= n:
		c.text(xa+(xb-xa+1-n)/2, y, label, ac.bold(), n)
	case xb+1+n <= m.lay.strip.x+m.lay.strip.w:
		c.text(xb+1, y, label, ac, n)
	case xa-n >= m.lay.strip.x:
		c.text(xa-n, y, label, ac, n)
	}
}
