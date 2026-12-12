package top

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/exp/trace"
)

// detail draws the detail pane of the selected row in r: what it is, its
// time in each state, and the sites it blocked at the longest.
func (m *model) detail(r rect, win []Frame) {
	c := &m.cv
	if r.w < 24 || r.h < 3 {
		return
	}
	m.lay.detail = r
	c.fill(r.x, r.y, r.w, r.h, cCard)
	rows := m.rows()
	sel := rows[m.cursor]
	sn := &m.snap
	x, y, w := r.x+2, r.y+1, r.w-4
	chip, name := "ALL", "all goroutines"
	var f blockFilter
	switch {
	case sel.lane == rowGroup:
		chip, name = "GROUP", groupName(sn, sel.group)
		f = blockFilter{group: sel.group, byGroup: true}
	case sel.lane >= 0:
		chip, name = "GOROUTINE", "g"+strconv.FormatUint(sn.Lane.gid[sel.lane], 10)
		f = blockFilter{gid: sn.Lane.gid[sel.lane], byGid: true}
	}
	n := len(chip) + 2
	c.fill(x, y, n, 1, cLine)
	c.text(x+1, y, chip, fg(cSub).bold(), n)
	c.text(x+n+2, y, name, fg(cText).bold(), w-n-2)
	if !m.lay.wide {
		y--
	}
	// What the goroutines of the row do now.
	var alive, running, waiting int
	for _, l := range sel.lanes {
		o := sn.Lane.open[l]
		if sn.Lane.dead[l] || o < 0 {
			continue
		}
		alive++
		switch trace.GoState(sn.Seg.state[o]) {
		case trace.GoRunning, trace.GoSyscall:
			running++
		case trace.GoWaiting:
			waiting++
		}
	}
	sub := fmt.Sprintf("%d goroutines  ·  %d running  ·  %d waiting", alive, running, waiting)
	if sel.lane >= 0 {
		sub = groupName(sn, sel.group)
	}
	if m.lay.wide {
		c.text(x, y+2, sub, fg(cMuted), w)
		y += 4
		h := r.y + r.h - y
		used := m.stateBars(x, y, w, min(nCatsShown+1, h/3))
		y += used + 1
		sh := min(r.y+r.h-1-y, 2+3*min(len(m.blocked(0, win, f)), 6))
		m.sites(x, y, w, sh, win, 0, f, true)
		y += sh + 1
		m.laneList(x, y, w, r.y+r.h-1-y, sel)
		return
	}
	c.textR(x+w, y+1, sub, fg(cMuted))
	half := w / 2
	m.stateBars(x, y+2, half-2, r.h-3)
	m.sites(x+half+1, y+2, w-half-1, r.h-3, win, 0, f, false)
}

const nCatsShown = 6

// laneList draws the goroutines of the selected row in h rows with the
// label: each one's state, and for a blocked one how long and where.
func (m *model) laneList(x, y, w, h int, sel row) {
	c := &m.cv
	if h < 2 {
		return
	}
	sn := &m.snap
	n := c.text(x, y, "GOROUTINES", fg(cMuted).bold(), w)
	c.text(x+n+2, y, strconv.Itoa(len(sel.lanes)), fg(cFaint), 8)
	for i, l := range sel.lanes {
		yy := y + 1 + i
		if i == h-1 {
			break
		}
		if i == h-2 && len(sel.lanes) > h-1 {
			c.text(x, yy, strconv.Itoa(len(sel.lanes)-i)+" more", fg(cFaint), w)
			break
		}
		c.text(x, yy, "g"+strconv.FormatUint(sn.Lane.gid[l], 10), fg(cSub), 8)
		o := sn.Lane.open[l]
		if sn.Lane.dead[l] || o < 0 {
			c.text(x+8, yy, "exited", fg(cFaint), 12)
			continue
		}
		k := segCat(trace.GoState(sn.Seg.state[o]), m.rcat[sn.Seg.reason[o]])
		c.text(x+8, yy, catName[k], fg(catColor[k]), 11)
		if at := sn.Lane.blockAt[l]; at != 0 {
			key := sn.Lane.blockK[l]
			d := fmtDur(time.Duration(int64(sn.Last) - at))
			c.textR(x+w, yy, d, fg(cText))
			m.stack(x+20, yy, w-20-len(d)-2, sn.Strs[uint32(key)])
		}
	}
}

// stateBars draws the share of each state in the selected row's time over
// the window, at most h rows with the label. It returns the rows used.
func (m *model) stateBars(x, y, w, h int) int {
	c := &m.cv
	c.text(x, y, "TIME IN STATE", fg(cMuted).bold(), w)
	t := m.totals(m.selAcc, m.barKey.cols)
	var order [nCats]cat
	var sum int64
	for i := range order {
		order[i] = cat(i)
		sum += t[i]
	}
	slices.SortStableFunc(order[1:], func(a, b cat) int { return int(sign(t[b] - t[a])) })
	if sum == 0 {
		c.text(x, y+1, "No goroutine time in the window.", fg(cFaint), w)
		return 2
	}
	lw, pw := 11, 5
	bw := w - lw - pw - 1
	n := 1
	for _, k := range order[1:] {
		if t[k] == 0 || n >= h {
			break
		}
		yy := y + n
		share := float64(t[k]) / float64(sum)
		c.text(x, yy, catName[k], fg(cSub), lw-1)
		if bw > 2 {
			c.hline(x+lw, yy, bw, '━', fg(cLine))
			c.hline(x+lw, yy, max(1, int(share*float64(bw)+0.5)), '━', fg(catColor[k]))
		}
		c.textR(x+w, yy, strconv.Itoa(int(share*100+0.5))+"%", fg(cText))
		n++
	}
	return n
}

func sign(v int64) int64 {
	switch {
	case v < 0:
		return -1
	case v > 0:
		return 1
	}
	return 0
}

// sites draws the sites where the goroutines that f picks blocked the
// longest in the window, h rows with the label. Wide, each site takes two
// lines: the reason with a bar and the time, then the stack.
func (m *model) sites(x, y, w, h int, win []Frame, slot int, f blockFilter, wide bool) {
	c := &m.cv
	if h < 2 {
		return
	}
	label, note := "BLOCKED ON", "in the window"
	if slot == 1 {
		label, note = "BLOCKED LONGEST IN THE WINDOW", "all goroutines"
	}
	c.text(x, y, label, fg(cMuted).bold(), w)
	c.textR(x+w, y, note, fg(cFaint))
	blk := m.blocked(slot, win, f)
	if len(blk) == 0 {
		c.text(x, y+2, "Nothing blocked in the window.", fg(cFaint), w)
		return
	}
	per := 1
	if wide {
		per = 3
		y++
	}
	top := blk[0].D
	for i, b := range blk {
		yy := y + 1 + i*per
		if yy+per-1 > y+h-1 || i == maxSites || m.lay.nSites == maxSiteRects {
			break
		}
		key := b.key
		j := m.lay.nSites
		m.lay.sites[j], m.lay.siteKey[j], m.lay.nSites = rect{x - 1, yy, w + 2, min(per, 2)}, key, j+1
		if m.siteOn && m.site == key {
			c.tint(x-1, yy, w+2, min(per, 2), cSel)
		} else if m.lay.sites[j].has(m.hx, m.hy) {
			c.tint(x-1, yy, w+2, min(per, 2), cHover)
		}
		col := catColor[reasonCat(b.Reason)]
		d := fmtDur(b.D)
		if wide {
			rw := min(18, w/3)
			c.text(x, yy, b.Reason, fg(col).bold(), rw-1)
			bw := w - rw - 11
			if bw > 2 {
				c.hline(x+rw, yy, bw, '━', fg(cLine))
				c.hline(x+rw, yy, max(1, int(float64(b.D)/float64(top)*float64(bw)+0.5)), '━', fg(col))
			}
			c.textR(x+w, yy, d, fg(cText))
			m.stack(x+2, yy+1, w-2, b.Stack)
			continue
		}
		rw := min(15, w/3)
		c.text(x, yy, b.Reason, fg(col), rw-1)
		c.textR(x+rw+9, yy, d, fg(cText))
		m.stack(x+rw+11, yy, w-rw-11, b.Stack)
	}
}

// stack draws a stack name from x in w cells: the first frame bright,
// the program's frames after it, and the runtime, wrappers and the
// library function it called dim.
func (m *model) stack(x, y, w int, s string) {
	c := &m.cv
	rest, in := s, ""
	if i := strings.Index(s, stackIn); i >= 0 {
		rest, in = s[:i], s[i:]
	}
	end := x + w
	for first := true; rest != "" && x < end; first = false {
		f, next := rest, ""
		if i := strings.Index(rest, " < "); i >= 0 {
			f, next = rest[:i], rest[i+3:]
		}
		if !first {
			x += c.text(x, y, " < ", fg(cFaint), end-x)
		}
		st := fg(cSub)
		switch {
		case strings.HasPrefix(f, "runtime.") || strings.Contains(f, "$thunk") || strings.Contains(f, ".gowrap"):
			st = fg(cFaint)
		case first:
			st = fg(cText)
		}
		x += c.text(x, y, f, st, end-x)
		rest = next
	}
	if in != "" && x < end {
		c.text(x, y, in, fg(cFaint), end-x)
	}
}
