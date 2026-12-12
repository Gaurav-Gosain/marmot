package top

import (
	"cmp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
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

var catName = [nCats]string{"", "running", "runnable", "syscall", "chan", "sync", "sleep", "GC", "I/O", "other wait"}

// segCat is the category of a segment in state st; rc is the category of
// its wait reason.
func segCat(st trace.GoState, rc cat) cat {
	switch st {
	case trace.GoRunning:
		return catRunning
	case trace.GoRunnable:
		return catRunnable
	case trace.GoSyscall:
		return catSyscall
	case trace.GoWaiting:
		return rc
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

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// The lane of a row that is not one goroutine.
const (
	rowAll   int32 = -2
	rowGroup int32 = -1
)

// A row of the lanes view: all goroutines, a group of goroutines with the
// same start function, or one goroutine of an open group.
type row struct {
	group uint32  // string id of the group; 0 is (runtime)
	lanes []int32 // lanes of the snapshot, a slice of model.laneIdx
	lane  int32   // the goroutine's lane, rowGroup or rowAll
}

type barKey struct {
	seq, openVer, top, n, sel, cols int
	t0, t1                          trace.Time
}

type blkKey struct {
	seq    int
	g0, g1 int64
	f      blockFilter
}

// blkCache holds the top sites of one filter and the buffers to compute
// them.
type blkCache struct {
	key blkKey
	sum map[uint64]int64
	out []Blocked
}

type model struct {
	st     *Store
	title  string
	snap   Snapshot
	seq    int // snapshots taken
	w, h   int
	follow bool
	paused bool
	width  int   // generations in the window
	wset   bool  // the user set the width
	end    int64 // absolute generation number of the last one in the window
	cursor int   // selected row
	top    int   // first row shown
	reveal bool  // scroll the cursor into view at the next draw
	open   map[uint32]bool
	// openVer counts changes of open, for the row cache.
	openVer int
	site    uint64 // the selected blocking site, when siteOn
	siteOn  bool
	hx, hy  int // the pointer, -1 when unknown
	drag    struct {
		on     bool
		anchor int64
		cols   colMap
	}
	cv  canvas
	lay layout

	// Sums of the window, once per frame.
	gcs         int32
	p99, stwMax time.Duration
	stw         []time.Duration

	// Caches, rebuilt when their key changes.
	rowKey   [2]int
	rowList  []row
	laneIdx  []int32
	nGroups  int
	rcat     []cat // category of each string id as a wait reason
	barKey   barKey
	acc      []int64 // lane time by acc row, column and category
	accRows  []int   // the row of each acc row
	selAcc   int     // the acc row of the cursor
	laneRows [][3]int32
	blk      [2]blkCache // the detail pane's sites and the window-wide ones
	siteGids []uint64    // goroutines that blocked at the selected site, sorted
}

func newModel(st *Store, title string) *model {
	m := &model{st: st, title: title, follow: true, width: 8, open: map[uint32]bool{},
		w: 100, h: 32, hx: -1, hy: -1, rowKey: [2]int{-1, -1}}
	for i := range m.blk {
		m.blk[i].sum = map[uint64]int64{}
		m.blk[i].key.seq = -1
	}
	return m
}

// lastGen is the absolute number of the newest generation.
func (m *model) lastGen() int64 { return m.snap.Dropped + int64(len(m.snap.Frames)) - 1 }

func (m *model) Init() tea.Cmd { return tick() }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		if !m.paused {
			m.snap = m.st.Snapshot()
			m.seq++
		}
		return m, tick()
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyPressMsg:
		if s := msg.String(); s == "q" || s == "ctrl+c" {
			return m, tea.Quit
		}
		m.key(msg.String())
	case tea.MouseMsg:
		m.mouse(msg)
	}
	return m, nil
}

// key applies one key press.
func (m *model) key(k string) {
	switch k {
	case "left", "h":
		m.setEnd(m.cur() - 1)
	case "right", "l":
		m.setEnd(m.cur() + 1)
	case "shift+left", "H":
		m.width++
		m.wset = true
	case "shift+right", "L":
		m.width = max(1, m.width-1)
		m.wset = true
	case "f":
		m.follow = true
	case "space", " ":
		m.paused = !m.paused
	case "up", "k":
		m.cursor, m.reveal = max(0, m.cursor-1), true
	case "down", "j":
		m.cursor, m.reveal = min(m.cursor+1, max(len(m.rows())-1, 0)), true
	case "enter":
		if rows := m.rows(); m.cursor < len(rows) && rows[m.cursor].lane == rowGroup {
			m.toggle(rows[m.cursor].group)
		}
	case "esc":
		m.siteOn = false
	}
}

func (m *model) toggle(g uint32) {
	m.open[g] = !m.open[g]
	m.openVer++
}

// setEnd moves the window to end at generation g, and follows the newest
// generation when g is it.
func (m *model) setEnd(g int64) {
	first, last := m.snap.Dropped, m.lastGen()
	m.end = min(max(g, first), max(last, first))
	m.follow = m.end >= last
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
	if m.follow && !m.wset {
		// The default window starts no earlier than the lanes, so the first
		// screen has no empty timeline. Moving left shows the older frames.
		a = min(max(a, int(m.snap.LaneGen-m.snap.Dropped)), b-1)
	}
	return m.snap.Frames[a:b]
}

// rows is the lanes view: all goroutines, one row per group of goroutines
// with the same start function, and one row per goroutine of an open
// group. It is rebuilt only for a new snapshot or a group opened.
func (m *model) rows() []row {
	if k := [2]int{m.seq, m.openVer}; k == m.rowKey {
		return m.rowList
	} else {
		m.rowKey = k
	}
	sn := &m.snap
	idx := m.laneIdx[:0]
	for i := range sn.Lane.gid {
		idx = append(idx, int32(i))
	}
	slices.SortFunc(idx, func(a, b int32) int {
		return cmp.Or(cmp.Compare(sn.Group(int(a)), sn.Group(int(b))), cmp.Compare(sn.Lane.gid[a], sn.Lane.gid[b]))
	})
	m.laneIdx = idx
	out := append(m.rowList[:0], row{lanes: idx, lane: rowAll})
	m.nGroups = 0
	for i := 0; i < len(idx); {
		g := sn.Lane.group[idx[i]]
		j := i
		for j < len(idx) && sn.Lane.group[idx[j]] == g {
			j++
		}
		m.nGroups++
		out = append(out, row{group: g, lanes: idx[i:j], lane: rowGroup})
		if m.open[g] {
			for k := i; k < j; k++ {
				out = append(out, row{group: g, lanes: idx[k : k+1], lane: idx[k]})
			}
		}
		i = j
	}
	m.rowList = out
	return out
}

// syncRcat extends the category table to the string ids of the snapshot.
func (m *model) syncRcat() {
	for i := len(m.rcat); i < len(m.snap.Strs); i++ {
		m.rcat = append(m.rcat, reasonCat(m.snap.Strs[i]))
	}
}

// bars sums the lane time of n rows from top, and of the cursor's row,
// over [t0, t1] into cols columns per category, in one pass over the
// segment columns. It reuses the buffers of the last call and does
// nothing when its inputs are unchanged.
func (m *model) bars(rows []row, top, n int, t0, t1 trace.Time, cols int) {
	k := barKey{m.seq, m.openVer, top, n, m.cursor, cols, t0, t1}
	if k == m.barKey && m.acc != nil {
		return
	}
	m.barKey = k
	m.accRows = m.accRows[:0]
	for i := range n {
		m.accRows = append(m.accRows, top+i)
	}
	m.selAcc = m.cursor - top
	if m.cursor < top || m.cursor >= top+n {
		m.selAcc = len(m.accRows)
		m.accRows = append(m.accRows, m.cursor)
	}
	stride := cols * int(nCats)
	need := len(m.accRows) * stride
	if cap(m.acc) < need {
		m.acc = make([]int64, need)
	}
	m.acc = m.acc[:need]
	clear(m.acc)
	sn := &m.snap
	nl := len(sn.Lane.gid)
	if cap(m.laneRows) < nl {
		m.laneRows = make([][3]int32, nl)
	}
	m.laneRows = m.laneRows[:nl]
	for i := range m.laneRows {
		m.laneRows[i] = [3]int32{-1, -1, -1}
	}
	// A lane is in at most three rows: all, its group and its own.
	for j, ri := range m.accRows {
		if ri >= len(rows) {
			continue
		}
		for _, l := range rows[ri].lanes {
			lr := &m.laneRows[l]
			for s := range lr {
				if lr[s] < 0 {
					lr[s] = int32(j)
					break
				}
			}
		}
	}
	span := int64(t1 - t0)
	if span <= 0 || cols <= 0 {
		return
	}
	m.syncRcat()
	for i := range sn.Seg.from {
		lr := m.laneRows[sn.Seg.lane[i]]
		if lr[0] < 0 {
			continue
		}
		from, to := sn.Seg.from[i], sn.Seg.to[i]
		if to == 0 {
			to = int64(t1)
		}
		if to <= int64(t0) || from >= int64(t1) {
			continue
		}
		c := segCat(trace.GoState(sn.Seg.state[i]), m.rcat[sn.Seg.reason[i]])
		if c == catNone {
			continue
		}
		from, to = max(from, int64(t0)), min(to, int64(t1))
		a := int((from - int64(t0)) * int64(cols) / span)
		z := min(int((to-int64(t0)-1)*int64(cols)/span), cols-1)
		for col := a; col <= z; col++ {
			cs := int64(t0) + int64(col)*span/int64(cols)
			ce := int64(t0) + int64(col+1)*span/int64(cols)
			d := min(to, ce) - max(from, cs)
			for _, j := range lr {
				if j < 0 {
					break
				}
				m.acc[int(j)*stride+col*int(nCats)+int(c)] += d
			}
		}
	}
}

// dom is the state with the most time in column col of acc row j.
func (m *model) dom(j, col, cols int) cat {
	a := m.acc[(j*cols+col)*int(nCats):][:nCats]
	best := catNone
	for c := catRunning; c < nCats; c++ {
		if a[c] > a[best] {
			best = c
		}
	}
	return best
}

// totals sums acc row j over its columns, by state.
func (m *model) totals(j, cols int) (t [nCats]int64) {
	a := m.acc[j*cols*int(nCats):][:cols*int(nCats)]
	for i, v := range a {
		t[i%int(nCats)] += v
	}
	return t
}

// blocked is the top blocking sites of the window that f picks, cached
// in slot per snapshot, window and filter.
func (m *model) blocked(slot int, win []Frame, f blockFilter) []Blocked {
	g0, g1 := win[0].Gen, win[len(win)-1].Gen
	k := blkKey{m.seq, g0, g1, f}
	b := &m.blk[slot]
	if k != b.key {
		b.key = k
		// Blocks still going count when the window ends now.
		b.out = m.snap.topBlocked(b.out[:0], b.sum, g0, g1, win[0].Start, g1 == m.lastGen(), f, maxSites)
	}
	return b.out
}

// markSite lists the goroutines that blocked at the selected site in the
// window.
func (m *model) markSite(win []Frame) {
	g0, g1 := win[0].Gen, win[len(win)-1].Gen
	m.siteGids = m.siteGids[:0]
	if m.siteOn {
		sn := &m.snap
		for i, g := range sn.Blk.gen {
			if g >= g0 && g <= g1 && sn.Blk.key[i] == m.site {
				m.siteGids = append(m.siteGids, sn.Blk.gid[i])
			}
		}
		for l, at := range sn.Lane.blockAt {
			if at != 0 && sn.Lane.blockK[l] == m.site && g1 == m.lastGen() {
				m.siteGids = append(m.siteGids, sn.Lane.gid[l])
			}
		}
		slices.Sort(m.siteGids)
	}
}

// atSite reports whether one of lanes blocked at the selected site.
func (m *model) atSite(lanes []int32) bool {
	if !m.siteOn || len(m.siteGids) == 0 {
		return false
	}
	for _, l := range lanes {
		if _, ok := slices.BinarySearch(m.siteGids, m.snap.Lane.gid[l]); ok {
			return true
		}
	}
	return false
}

func (m *model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	v.WindowTitle = "marmot top: " + m.title
	return v
}

// render draws the screen at m.w by m.h and encodes it.
func (m *model) render() string {
	m.draw()
	return string(m.cv.ansi())
}
