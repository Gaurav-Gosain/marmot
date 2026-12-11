package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"golang.org/x/exp/trace"
)

// A lane cell shows the state that took the most time in its stretch.
type cat uint8

const (
	catNone cat = iota
	catRunning
	catRunnable
	catSyscall
	catChan
	catSync
	catSleep
	catGC
	catIO
	catWait
	nCats
)

var catStyle = [nCats]lipgloss.Style{
	catNone:     lipgloss.NewStyle(),
	catRunning:  lipgloss.NewStyle().Foreground(lipgloss.Color("#5fd75f")),
	catRunnable: lipgloss.NewStyle().Foreground(lipgloss.Color("#d7d75f")),
	catSyscall:  lipgloss.NewStyle().Foreground(lipgloss.Color("#d75fd7")),
	catChan:     lipgloss.NewStyle().Foreground(lipgloss.Color("#5f87ff")),
	catSync:     lipgloss.NewStyle().Foreground(lipgloss.Color("#ff5f5f")),
	catSleep:    lipgloss.NewStyle().Foreground(lipgloss.Color("#808080")),
	catGC:       lipgloss.NewStyle().Foreground(lipgloss.Color("#ffaf5f")),
	catIO:       lipgloss.NewStyle().Foreground(lipgloss.Color("#5fd7d7")),
	catWait:     lipgloss.NewStyle().Foreground(lipgloss.Color("#8787af")),
}

var catName = [nCats]string{"", "running", "runnable", "syscall", "chan", "sync", "sleep", "GC", "I/O", "other wait"}

func segCat(st trace.GoState, reason string) cat {
	switch st {
	case trace.GoRunning:
		return catRunning
	case trace.GoRunnable:
		return catRunnable
	case trace.GoSyscall:
		return catSyscall
	case trace.GoWaiting:
		return reasonCat(reason)
	}
	return catNone
}

func reasonCat(r string) cat {
	switch {
	case strings.Contains(r, "chan") || strings.Contains(r, "select"):
		return catChan
	case strings.Contains(r, "sync") || strings.Contains(r, "Mutex") || strings.Contains(r, "Cond") || strings.Contains(r, "WaitGroup") || strings.Contains(r, "semacquire"):
		return catSync
	case strings.Contains(r, "sleep"):
		return catSleep
	case strings.Contains(r, "GC") || strings.Contains(r, "garbage"):
		return catGC
	case strings.Contains(r, "network") || strings.Contains(r, "IO") || strings.Contains(r, "poll"):
		return catIO
	}
	return catWait
}

var (
	dim   = lipgloss.NewStyle().Foreground(lipgloss.Color("#808080"))
	bold  = lipgloss.NewStyle().Bold(true)
	sel   = lipgloss.NewStyle().Reverse(true)
	inWin = lipgloss.NewStyle().Foreground(lipgloss.Color("#87d7ff"))
)

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

type model struct {
	st     *Store
	title  string
	snap   Snapshot
	w, h   int
	follow bool
	width  int   // generations in the window
	end    int64 // absolute generation number of the last one in the window
	cursor int   // row of the lanes view
	open   map[string]bool
	paused bool
}

func newModel(st *Store, title string) *model {
	return &model{st: st, title: title, follow: true, width: 8, open: map[string]bool{}, w: 100, h: 32}
}

// lastGen is the absolute number of the newest generation.
func (m *model) lastGen() int64 { return m.snap.Dropped + int64(len(m.snap.Frames)) - 1 }

func (m *model) Init() tea.Cmd { return tick() }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		if !m.paused {
			m.snap = m.st.Snapshot()
		}
		return m, tick()
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyPressMsg:
		m.key(msg.String())
		if s := msg.String(); s == "q" || s == "ctrl+c" {
			return m, tea.Quit
		}
	}
	return m, nil
}

// key applies one key press.
func (m *model) key(k string) {
	first, last := m.snap.Dropped, m.lastGen()
	switch k {
	case "left", "h":
		m.end, m.follow = m.cur()-1, false
	case "right", "l":
		m.end = m.cur() + 1
		if m.end >= last {
			m.follow = true
		}
	case "shift+left", "H":
		m.width++
	case "shift+right", "L":
		m.width = max(1, m.width-1)
	case "f":
		m.follow = true
	case "space", " ":
		m.paused = !m.paused
	case "up", "k":
		m.cursor = max(0, m.cursor-1)
	case "down", "j":
		m.cursor++
	case "enter":
		if rows := m.rows(); m.cursor < len(rows) && rows[m.cursor].lane < 0 {
			g := rows[m.cursor].group
			m.open[g] = !m.open[g]
		}
	}
	m.end = min(max(m.end, first), max(last, first))
}

// cur is the absolute number of the last generation in the window.
func (m *model) cur() int64 {
	if m.follow {
		return m.lastGen()
	}
	return m.end
}

// window returns the frames of the window.
func (m *model) window() []Frame {
	n := len(m.snap.Frames)
	if n == 0 {
		return nil
	}
	b := int(min(max(m.cur()-m.snap.Dropped, 0), int64(n-1))) + 1
	a := max(b-m.width, 0)
	return m.snap.Frames[a:b]
}

type row struct {
	group string
	lanes []int // rows of the snapshot's lane columns
	lane  int   // -1 for a group row
}

// rows is the lanes view: one row per group of goroutines with the same
// start function, and one row per goroutine of an open group.
func (m *model) rows() []row {
	sn := &m.snap
	idx := make([]int, len(sn.Lane.gid))
	for i := range idx {
		idx[i] = i
	}
	slices.SortFunc(idx, func(a, b int) int {
		return cmp.Or(cmp.Compare(sn.Group(a), sn.Group(b)), cmp.Compare(sn.Lane.gid[a], sn.Lane.gid[b]))
	})
	var out []row
	for i := 0; i < len(idx); {
		g := sn.Group(idx[i])
		j := i
		for j < len(idx) && sn.Group(idx[j]) == g {
			j++
		}
		out = append(out, row{group: g, lanes: idx[i:j], lane: -1})
		if m.open[g] {
			for _, l := range idx[i:j] {
				out = append(out, row{group: g, lanes: []int{l}, lane: l})
			}
		}
		i = j
	}
	return out
}

func (m *model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "marmot top: " + m.title
	return v
}

// render draws the screen at m.w by m.h.
func (m *model) render() string {
	var b strings.Builder
	win := m.window()
	state := "live"
	switch {
	case m.snap.Ended && m.snap.Err != nil:
		state = "error: " + m.snap.Err.Error()
	case m.snap.Ended:
		state = "ended"
	case m.paused:
		state = "paused"
	case !m.follow:
		state = "held"
	}
	span := time.Duration(0)
	if len(win) > 0 {
		span = win[len(win)-1].End.Sub(win[0].Start)
	}
	fmt.Fprintf(&b, "%s  %s  %s  gen %d  window %d gen, %s", bold.Render("marmot top"), m.title, state,
		m.lastGen()+1, len(win), span.Round(time.Millisecond))
	if len(m.snap.Frames) == 0 {
		b.WriteString("\n\nwaiting for the first generation of the trace\n")
		return b.String()
	}
	b.WriteString("\n")
	b.WriteString(m.strip(win))
	lanesH := max(m.h-1-4-1-8-2, 3)
	b.WriteString(m.lanes(win, lanesH))
	b.WriteString(m.blocked(win, 7))
	b.WriteString(dim.Render("←/→ move  shift+←/→ widen/narrow  f follow  space pause  ↑/↓ select  enter open  q quit"))
	return b.String()
}

const labelW = 12

// strip draws the sparklines: one column per generation, the window in
// another colour, and the values of the window at the right.
func (m *model) strip(win []Frame) string {
	valW := 30
	cols := max(m.w-labelW-valW-2, 8)
	fr := m.snap.Frames
	if len(fr) > cols {
		fr = fr[len(fr)-cols:]
	}
	winStart, winEnd := trace.Time(0), trace.Time(0)
	if len(win) > 0 {
		winStart, winEnd = win[0].Start, win[len(win)-1].Start
	}
	line := func(label string, val func(Frame) float64, text string) string {
		top := 0.0
		for _, f := range fr {
			top = max(top, val(f))
		}
		var s strings.Builder
		s.WriteString(fmt.Sprintf("%-*s", labelW, label))
		for _, f := range fr {
			c := spark(val(f), top)
			if f.Start >= winStart && f.Start <= winEnd {
				s.WriteString(inWin.Render(c))
			} else {
				s.WriteString(dim.Render(c))
			}
		}
		s.WriteString(strings.Repeat(" ", cols-len(fr)+2))
		s.WriteString(text)
		return s.String() + "\n"
	}
	last := win[len(win)-1]
	gcs := int32(0)
	p99, mx := stwP99(win)
	for _, f := range win {
		gcs += f.GCs
	}
	var b strings.Builder
	b.WriteString(line("heap", func(f Frame) float64 { return float64(max(f.Heap, 1)) },
		fmt.Sprintf("%s of goal %s", mb(last.Heap), mb(last.Goal))))
	b.WriteString(line("goroutines", func(f Frame) float64 { return float64(f.Goroutines) },
		fmt.Sprintf("%d, %d running", last.Goroutines, last.Running)))
	b.WriteString(line("GC", func(f Frame) float64 { return float64(f.GCs) },
		fmt.Sprintf("%d cycles in the window", gcs)))
	b.WriteString(line("STW", func(f Frame) float64 { return float64(f.STWMax) },
		fmt.Sprintf("p99 %s, max %s", p99.Round(time.Microsecond), mx.Round(time.Microsecond))))
	return b.String()
}

// stwP99 is the p99 and the longest stop-the-world pause of frames, from
// the 8 longest pauses each frame keeps (exact while the top 1% of the
// pauses fits in them).
func stwP99(frames []Frame) (p99, mx time.Duration) {
	var n int32
	var top []time.Duration
	for _, f := range frames {
		n += f.STWN
		for _, d := range f.STWs {
			if d > 0 {
				top = append(top, d)
			}
		}
	}
	if n == 0 || len(top) == 0 {
		return 0, 0
	}
	slices.Sort(top)
	slices.Reverse(top)
	k := int(n) - (int(n)*99+99)/100 // pauses above the p99
	return top[min(k, len(top)-1)], top[0]
}

var sparks = []rune(" ▁▂▃▄▅▆▇█")

func spark(v, top float64) string {
	if top <= 0 || v <= 0 {
		return string(sparks[0])
	}
	i := int(v / top * float64(len(sparks)-1))
	return string(sparks[min(max(i, 1), len(sparks)-1)])
}

func mb(v uint64) string { return fmt.Sprintf("%.1f MB", float64(v)/(1<<20)) }

// lanes draws the rows of the lanes view over the window, h lines.
func (m *model) lanes(win []Frame, h int) string {
	rows := m.rows()
	m.cursor = min(m.cursor, max(len(rows)-1, 0))
	var b strings.Builder
	nameW := 28
	cols := max(m.w-nameW-1, 8)
	fmt.Fprintf(&b, "%s\n", dim.Render(fmt.Sprintf("%-*s %s", nameW, fmt.Sprintf("goroutines (%d groups)", m.groups(rows)), legend())))
	top := max(0, m.cursor-h+2)
	shown := rows[top:min(len(rows), top+h-1)]
	bars := m.bars(shown, win[0].Start, win[len(win)-1].End, cols)
	for i, r := range shown {
		name := ""
		if r.lane < 0 {
			mark := "▸"
			if m.open[r.group] {
				mark = "▾"
			}
			name = fmt.Sprintf("%s %s (%d)", mark, r.group, len(r.lanes))
		} else {
			name = fmt.Sprintf("    g%d", m.snap.Lane.gid[r.lane])
		}
		name = fit(name, nameW)
		if top+i == m.cursor {
			name = sel.Render(name)
		}
		b.WriteString(name + " " + bars[i] + "\n")
	}
	for i := len(shown); i < h-1; i++ {
		b.WriteString("\n")
	}
	return b.String()
}

func (m *model) groups(rows []row) int {
	n := 0
	for _, r := range rows {
		if r.lane < 0 {
			n++
		}
	}
	return n
}

func legend() string {
	var s []string
	for c := catRunning; c < nCats; c++ {
		s = append(s, catStyle[c].Render("█")+dim.Render(catName[c]))
	}
	return strings.Join(s, " ")
}

// bars draws cols cells per row over [t0, t1] in one pass over the
// segment columns: each cell shows the state its lanes spent the most time
// in during its stretch.
func (m *model) bars(rows []row, t0, t1 trace.Time, cols int) []string {
	out := make([]string, len(rows))
	if t1 <= t0 {
		return out
	}
	sn := &m.snap
	// Rows of each lane (a lane is in its group row and, when the group is
	// open, in its own row).
	rowsOf := make([][]int, len(sn.Lane.gid))
	for i, r := range rows {
		for _, l := range r.lanes {
			rowsOf[l] = append(rowsOf[l], i)
		}
	}
	acc := make([][nCats]int64, len(rows)*cols)
	span := int64(t1 - t0)
	for i := range sn.Seg.from {
		rs := rowsOf[sn.Seg.lane[i]]
		if len(rs) == 0 {
			continue
		}
		from, to := sn.Seg.from[i], sn.Seg.to[i]
		if to == 0 {
			to = int64(t1)
		}
		if to <= int64(t0) || from >= int64(t1) {
			continue
		}
		from, to = max(from, int64(t0)), min(to, int64(t1))
		c := segCat(trace.GoState(sn.Seg.state[i]), sn.Strs[sn.Seg.reason[i]])
		a := int((from - int64(t0)) * int64(cols) / span)
		z := min(int((to-int64(t0)-1)*int64(cols)/span), cols-1)
		for col := a; col <= z; col++ {
			cs := int64(t0) + int64(col)*span/int64(cols)
			ce := int64(t0) + int64(col+1)*span/int64(cols)
			d := min(to, ce) - max(from, cs)
			for _, r := range rs {
				acc[r*cols+col][c] += d
			}
		}
	}
	for r := range rows {
		var b strings.Builder
		for col := range cols {
			a := acc[r*cols+col]
			best := catNone
			for c := catRunning; c < nCats; c++ {
				if a[c] > a[best] {
					best = c
				}
			}
			if best == catNone {
				b.WriteByte(' ')
				continue
			}
			b.WriteString(catStyle[best].Render("█"))
		}
		out[r] = b.String()
	}
	return out
}

// blocked draws the sites that blocked the longest in the window, h lines.
func (m *model) blocked(win []Frame, h int) string {
	var b strings.Builder
	b.WriteString(dim.Render("blocked longest in the window") + "\n")
	// Blocks still going count when the window ends now.
	ongoing := win[len(win)-1].Gen == m.lastGen()
	top := m.snap.TopBlocked(win[0].Gen, win[len(win)-1].Gen, win[0].Start, ongoing, h-1)
	for _, t := range top {
		line := fmt.Sprintf("%9s  %-22s %s", t.D.Round(time.Microsecond), fit(t.Reason, 22), t.Stack)
		b.WriteString(catStyle[reasonCat(t.Reason)].Render("█") + " " + fit(line, m.w-2) + "\n")
	}
	for i := len(top); i < h-1; i++ {
		b.WriteString("\n")
	}
	return b.String()
}

// fit pads or cuts s to w columns.
func fit(s string, w int) string {
	r := []rune(s)
	if len(r) > w {
		return string(r[:max(w-1, 0)]) + "…"
	}
	return s + strings.Repeat(" ", w-len(r))
}
