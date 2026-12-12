package top

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/exp/trace"
)

// The store is columnar: one slice per field, goroutines and strings as
// int ids, no per-event structs with pointers. Segments (a goroutine in one
// state) are rows of segCols in creation order, lanes (goroutines) rows of
// laneCols, blocked time rows of blkCols. A generation is a Frame in a
// ring. Trimming compacts the columns.

// strTab interns strings: id 0 is "".
type strTab struct {
	ids map[string]uint32
	s   []string
}

func (t *strTab) id(s string) uint32 {
	if id, ok := t.ids[s]; ok {
		return id
	}
	id := uint32(len(t.s))
	t.ids[s] = id
	t.s = append(t.s, s)
	return id
}

// segCols: one row per segment.
type segCols struct {
	from, to []int64  // trace times; to is 0 while the segment is open
	lane     []int32  // row in laneCols
	state    []uint8  // trace.GoState
	reason   []uint32 // string id of the wait reason
}

func (c *segCols) n() int { return len(c.from) }

// laneCols: one row per goroutine.
type laneCols struct {
	gid     []uint64
	group   []uint32 // string id of the group, 0 while unknown
	open    []int32  // row of its open segment, or -1
	dead    []bool
	blockAt []int64  // when it blocked, 0 when not blocked
	blockK  []uint64 // the blocking site (blockKey) while blocked
}

// blkCols: one row per block that ended: generation, site, duration, and
// the group and goroutine that blocked.
type blkCols struct {
	gen   []int64
	key   []uint64
	dur   []int64
	group []uint32
	gid   []uint64
}

// blkAgg keys the block row of a site and a goroutine in a generation.
type blkAgg struct{ key, gid uint64 }

// A blockKey packs the string ids of a wait reason and a stack.
func blockKey(reason, stack uint32) uint64 { return uint64(reason)<<32 | uint64(stack) }

// A Frame is what one generation of the trace says: the strip shows one
// frame per column.
type Frame struct {
	Gen        int64      // absolute generation number
	Start, End trace.Time // first and last event
	Heap, Goal uint64     // the last values in the generation (bytes)
	Goroutines int32      // goroutines alive at the end
	Running    int32      // goroutines running or in a system call at the end
	GCs        int32      // GC cycles that began
	STWN       int32      // stop-the-world pauses
	STWMax     time.Duration
	STWSum     time.Duration
	STWs       [8]time.Duration // the longest pauses, for the p99 of a window
}

// Store holds the last frames and the goroutine lanes of a trace. Ingest
// adds events. It keeps at most maxFrames frames and maxSegs segments. The
// frames are small and go only past maxFrames; the lanes and the blocks
// start at a later generation (laneGen) when the segments of all frames do
// not fit. The viewer's memory stays bounded.
type Store struct {
	mu        sync.Mutex
	maxFrames int
	maxSegs   int
	frames    []Frame // a ring of maxFrames
	head, n   int     // index of the oldest frame, frames in the ring
	cur       Frame
	started   bool
	gens      int64 // generations begun
	strs      strTab
	seg       segCols
	lane      laneCols
	laneOf    map[trace.GoID]int32
	blk       blkCols
	stwAt     map[string]trace.Time
	stackIDs  map[stackKey]uint32 // this generation's stack names
	blkIdx    map[blkAgg]int32    // this generation's block rows
	laneGen   int64               // the first generation with lanes and blocks
	events    int64
	last      trace.Time
	err       error
	ended     bool
}

type stackKey struct {
	st trace.Stack
	n  int
}

// NewStore returns a store that keeps maxFrames frames and maxSegs lane
// segments.
func NewStore(maxFrames, maxSegs int) *Store {
	s := &Store{
		maxFrames: max(maxFrames, 1),
		maxSegs:   maxSegs,
		laneOf:    map[trace.GoID]int32{},
		stwAt:     map[string]trace.Time{},
		stackIDs:  map[stackKey]uint32{},
		blkIdx:    map[blkAgg]int32{},
		strs:      strTab{ids: map[string]uint32{"": 0}, s: []string{""}},
	}
	s.frames = make([]Frame, s.maxFrames)
	return s
}

const (
	metricHeap = "/memory/classes/heap/objects:bytes"
	metricGoal = "/gc/heap/goal:bytes"
	// tracerGroup holds the goroutines of the tracer.
	tracerGroup = "(tracer)"
)

// Ingest adds one event.
func (s *Store) Ingest(ev *trace.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events++
	t := ev.Time()
	s.last = max(s.last, t)
	if ev.Kind() == trace.EventSync || !s.started {
		s.newFrame(t)
	}
	f := &s.cur
	switch ev.Kind() {
	case trace.EventMetric:
		m := ev.Metric()
		switch m.Name {
		case metricHeap:
			f.Heap = m.Value.Uint64()
		case metricGoal:
			f.Goal = m.Value.Uint64()
		}
	case trace.EventRangeBegin:
		r := ev.Range()
		switch {
		case strings.HasPrefix(r.Name, "GC concurrent mark"):
			f.GCs++
		case strings.HasPrefix(r.Name, "stop-the-world"):
			s.stwAt[r.Name] = t
		}
	case trace.EventRangeEnd:
		r := ev.Range()
		if at, ok := s.stwAt[r.Name]; ok {
			delete(s.stwAt, r.Name)
			d := t.Sub(at)
			f.STWN++
			f.STWSum += d
			f.STWMax = max(f.STWMax, d)
			// Keep the 8 longest: the p99 of a window needs the top 1%.
			if i := slices.Index(f.STWs[:], 0); i >= 0 {
				f.STWs[i] = d
			} else if j := minIndex(f.STWs[:]); d > f.STWs[j] {
				f.STWs[j] = d
			}
		}
	case trace.EventStateTransition:
		st := ev.StateTransition()
		if st.Resource.Kind == trace.ResourceGoroutine {
			s.goTransition(t, st)
		}
	}
	f.End = t
}

func minIndex(d []time.Duration) int {
	j := 0
	for i := range d {
		if d[i] < d[j] {
			j = i
		}
	}
	return j
}

func (s *Store) newFrame(t trace.Time) {
	if s.started {
		s.cur.Goroutines, s.cur.Running = s.counts()
		s.push(s.cur)
	}
	clear(s.stackIDs) // stack IDs are per generation
	clear(s.blkIdx)   // block rows are per generation
	s.started = true
	s.cur = Frame{Gen: s.gens, Start: t, End: t, Heap: s.cur.Heap, Goal: s.cur.Goal}
	s.gens++
	s.trim()
}

// push adds a finished frame to the ring.
func (s *Store) push(f Frame) {
	if s.n == len(s.frames) {
		s.head = (s.head + 1) % len(s.frames)
		s.n--
	}
	s.frames[(s.head+s.n)%len(s.frames)] = f
	s.n++
}

// frameAt is the i-th oldest frame in the ring.
func (s *Store) frameAt(i int) Frame { return s.frames[(s.head+i)%len(s.frames)] }

func (s *Store) counts() (alive, running int32) {
	for i := range s.lane.gid {
		if s.lane.dead[i] || s.lane.open[i] < 0 {
			continue
		}
		alive++
		if st := trace.GoState(s.seg.state[s.lane.open[i]]); st == trace.GoRunning || st == trace.GoSyscall {
			running++
		}
	}
	return
}

// trim keeps every frame of the ring (push drops the oldest past
// maxFrames) and the lanes and blocks from generation laneGen on. While the
// segments are over maxSegs it moves laneGen forward one generation at a
// time; at the frame in progress only the open segments stay. Frames are
// small, so the strip keeps its whole history when the lanes cannot.
func (s *Store) trim() {
	s.laneGen = max(s.laneGen, s.cur.Gen-int64(s.n))
	s.compact(s.genStart(s.laneGen), s.laneGen)
	for s.seg.n() > s.maxSegs && s.laneGen < s.cur.Gen {
		s.laneGen++
		s.compact(s.genStart(s.laneGen), s.laneGen)
	}
	if s.seg.n() > s.maxSegs {
		s.compact(int64(s.cur.End)+1, s.laneGen) // over the cap in one generation: only open segments stay
	}
}

// genStart is the start time of generation g, kept or in progress.
func (s *Store) genStart(g int64) int64 {
	if i := g - (s.cur.Gen - int64(s.n)); i >= 0 && i < int64(s.n) {
		return int64(s.frameAt(int(i)).Start)
	}
	return int64(s.cur.Start)
}

// compact drops the segments that ended before from and the blocks of
// generations before gen, and the dead goroutines left with no segment.
func (s *Store) compact(from, gen int64) {
	clear(s.blkIdx) // the rows move
	// Blocks.
	k := 0
	for i := range s.blk.gen {
		if s.blk.gen[i] >= gen {
			s.blk.gen[k], s.blk.key[k], s.blk.dur[k] = s.blk.gen[i], s.blk.key[i], s.blk.dur[i]
			s.blk.group[k], s.blk.gid[k] = s.blk.group[i], s.blk.gid[i]
			k++
		}
	}
	s.blk.gen, s.blk.key, s.blk.dur = s.blk.gen[:k], s.blk.key[:k], s.blk.dur[:k]
	s.blk.group, s.blk.gid = s.blk.group[:k], s.blk.gid[:k]
	// Segments, and which lanes keep one.
	keep := make([]bool, len(s.lane.gid))
	k = 0
	for i := range s.seg.from {
		if to := s.seg.to[i]; to != 0 && to < from {
			continue
		}
		s.seg.from[k], s.seg.to[k], s.seg.lane[k], s.seg.state[k], s.seg.reason[k] = s.seg.from[i], s.seg.to[i], s.seg.lane[i], s.seg.state[i], s.seg.reason[i]
		keep[s.seg.lane[k]] = true
		k++
	}
	s.seg.from, s.seg.to, s.seg.lane, s.seg.state, s.seg.reason = s.seg.from[:k], s.seg.to[:k], s.seg.lane[:k], s.seg.state[:k], s.seg.reason[:k]
	// Lanes: drop the dead ones with no segment, renumber the rest.
	remap := make([]int32, len(s.lane.gid))
	k = 0
	for i := range s.lane.gid {
		if s.lane.dead[i] && !keep[i] {
			delete(s.laneOf, trace.GoID(s.lane.gid[i]))
			remap[i] = -1
			continue
		}
		remap[i] = int32(k)
		s.lane.gid[k], s.lane.group[k], s.lane.dead[k], s.lane.blockAt[k], s.lane.blockK[k] = s.lane.gid[i], s.lane.group[i], s.lane.dead[i], s.lane.blockAt[i], s.lane.blockK[i]
		s.lane.open[k] = -1
		s.laneOf[trace.GoID(s.lane.gid[k])] = int32(k)
		k++
	}
	s.lane.gid, s.lane.group, s.lane.open, s.lane.dead, s.lane.blockAt, s.lane.blockK = s.lane.gid[:k], s.lane.group[:k], s.lane.open[:k], s.lane.dead[:k], s.lane.blockAt[:k], s.lane.blockK[:k]
	for i := range s.seg.lane {
		l := remap[s.seg.lane[i]]
		s.seg.lane[i] = l
		if s.seg.to[i] == 0 {
			s.lane.open[l] = int32(i)
		}
	}
}

// stackID interns the name of the top n frames of st, from the first
// frame outside the runtime when there is one.
func (s *Store) stackID(st trace.Stack, n int) uint32 {
	key := stackKey{st, n}
	if id, ok := s.stackIDs[key]; ok {
		return id
	}
	var frames []trace.StackFrame
	for f := range st.Frames() {
		frames = append(frames, f)
	}
	// Start at the innermost frame of the program's own code, and name the
	// library function it called after it: "main.worker:29 < ... · in
	// sync.(*Mutex).Lock:46". Without such a frame, start outside the
	// runtime.
	i := 0
	for i < len(frames) && !userFunc(frames[i].Func) {
		i++
	}
	in := i > 0 && i < len(frames)
	if i == len(frames) {
		i = 0
		for i < len(frames) && strings.HasPrefix(frames[i].Func, "runtime.") {
			i++
		}
		if i == len(frames) {
			i = 0
		}
	}
	var b strings.Builder
	for j, f := range frames[i:min(i+n, len(frames))] {
		if j > 0 {
			b.WriteString(" < ")
		}
		fmt.Fprintf(&b, "%s:%d", shortFunc(f.Func), f.Line)
	}
	if in {
		fmt.Fprintf(&b, "%s%s:%d", stackIn, shortFunc(frames[i-1].Func), frames[i-1].Line)
	}
	id := s.strs.id(b.String())
	s.stackIDs[key] = id
	return id
}

func (s *Store) goTransition(t trace.Time, st trace.StateTransition) {
	gid := st.Resource.Goroutine()
	from, to := st.Goroutine()
	l, ok := s.laneOf[gid]
	if !ok {
		l = int32(len(s.lane.gid))
		s.laneOf[gid] = l
		s.lane.gid = append(s.lane.gid, uint64(gid))
		s.lane.group = append(s.lane.group, 0)
		s.lane.open = append(s.lane.open, -1)
		s.lane.dead = append(s.lane.dead, false)
		s.lane.blockAt = append(s.lane.blockAt, 0)
		s.lane.blockK = append(s.lane.blockK, 0)
	}
	if s.lane.group[l] == 0 && st.Stack != trace.NoStack {
		if g, ok := groupOf(st.Stack); ok {
			s.lane.group[l] = s.strs.id(g)
		}
	}
	// A status event at the start of a generation repeats the state.
	if from == to {
		return
	}
	if o := s.lane.open[l]; o >= 0 {
		s.seg.to[o] = int64(t)
		s.lane.open[l] = -1
	}
	if at := s.lane.blockAt[l]; at != 0 && from == trace.GoWaiting {
		s.lane.blockAt[l] = 0
		if s.userGroup(s.lane.group[l]) {
			// One row per site and goroutine in a generation.
			k := blkAgg{s.lane.blockK[l], uint64(gid)}
			if j, ok := s.blkIdx[k]; ok {
				s.blk.dur[j] += int64(t) - at
			} else {
				s.blkIdx[k] = int32(len(s.blk.gen))
				s.blk.gen = append(s.blk.gen, s.cur.Gen)
				s.blk.key = append(s.blk.key, s.lane.blockK[l])
				s.blk.dur = append(s.blk.dur, int64(t)-at)
				s.blk.group = append(s.blk.group, s.lane.group[l])
				s.blk.gid = append(s.blk.gid, uint64(gid))
			}
		}
	}
	if to == trace.GoNotExist {
		s.lane.dead[l] = true
		return
	}
	var reason uint32
	if to == trace.GoWaiting {
		r := st.Reason
		if r == "" && from == trace.GoUndetermined {
			r = "waiting before the trace"
		}
		reason = s.strs.id(r)
		var stack uint32
		if st.Stack != trace.NoStack {
			stack = s.stackID(st.Stack, 4)
		}
		s.lane.blockAt[l] = int64(t)
		s.lane.blockK[l] = blockKey(reason, stack)
	}
	s.lane.open[l] = int32(s.seg.n())
	s.seg.from = append(s.seg.from, int64(t))
	s.seg.to = append(s.seg.to, 0)
	s.seg.lane = append(s.seg.lane, l)
	s.seg.state = append(s.seg.state, uint8(to))
	s.seg.reason = append(s.seg.reason, reason)
	if s.seg.n() > 2*s.maxSegs {
		s.compact(int64(t)+1, s.laneGen) // over the cap in one generation
		s.laneGen = s.cur.Gen
	}
}

// userGroup reports whether the blocked time of a group counts: not the
// tracer's goroutines, and not those with only runtime frames (GC workers
// and the like), which the program cannot change.
func (s *Store) userGroup(g uint32) bool { return g != 0 && s.strs.s[g] != tracerGroup }

// groupOf names the group of a goroutine from one of its stacks: the
// outermost frame that is not the runtime's start code or a wrapper of the
// go statement (a marmot start stack has only runtime.gostart, so the
// group comes from a later stack then). The tracer's goroutines go to
// tracerGroup.
func groupOf(st trace.Stack) (string, bool) {
	var frames []string
	for f := range st.Frames() {
		frames = append(frames, f.Func)
	}
	for _, fn := range frames {
		if strings.HasPrefix(fn, "runtime.traceTicker") || strings.HasPrefix(fn, "runtime.traceAutoWrite") || strings.HasPrefix(fn, "runtime.StartTrace") {
			return tracerGroup, true
		}
	}
	for i := len(frames) - 1; i >= 0; i-- {
		fn := frames[i]
		if fn == "" || fn == "runtime" || strings.HasPrefix(fn, "runtime.") || strings.Contains(fn, "$thunk") || strings.Contains(fn, ".gowrap") {
			continue
		}
		return shortFunc(fn), true
	}
	return "", false
}

// stackIn joins the frames of a stack name to the library function that
// its first frame called.
const stackIn = " · in "

// userFunc reports whether fn is the program's own code: not a package of
// the standard library (whose import paths have no dot in the first
// element), except main, and not a wrapper of a go statement.
func userFunc(fn string) bool {
	if fn == "" || strings.Contains(fn, "$thunk") || strings.Contains(fn, ".gowrap") {
		return false
	}
	path := fn
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		first, _, _ := strings.Cut(path, "/")
		return strings.Contains(first, ".")
	}
	pkg, _, _ := strings.Cut(path, ".")
	return pkg == "main"
}

// shortFunc drops the package path from a function name.
func shortFunc(fn string) string {
	if i := strings.LastIndexByte(fn, '/'); i >= 0 {
		fn = fn[i+1:]
	}
	return fn
}

// A Snapshot is a copy of the store for one render: the frames oldest
// first (the one in progress last), copies of the columns, and the string
// table (append-only, so a prefix of it is safe to share).
type Snapshot struct {
	Frames  []Frame
	Strs    []string
	Seg     segCols
	Lane    laneCols
	Blk     blkCols
	Last    trace.Time
	Events  int64
	Dropped int64 // generations dropped from the ring
	LaneGen int64 // the first generation with lanes and blocks
	Open    bool  // the last frame is the generation in progress
	Err     error
	Ended   bool
}

// Snapshot copies the store.
func (s *Store) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := Snapshot{Strs: s.strs.s[:len(s.strs.s):len(s.strs.s)], Last: s.last, Events: s.events, Err: s.err, Ended: s.ended, LaneGen: s.laneGen}
	for i := range s.n {
		snap.Frames = append(snap.Frames, s.frameAt(i))
	}
	if s.started {
		snap.Open = true
		f := s.cur
		f.Goroutines, f.Running = s.counts()
		snap.Frames = append(snap.Frames, f)
	}
	if len(snap.Frames) > 0 {
		snap.Dropped = snap.Frames[0].Gen
	}
	snap.Seg = segCols{slices.Clone(s.seg.from), slices.Clone(s.seg.to), slices.Clone(s.seg.lane), slices.Clone(s.seg.state), slices.Clone(s.seg.reason)}
	snap.Lane = laneCols{slices.Clone(s.lane.gid), slices.Clone(s.lane.group), slices.Clone(s.lane.open), slices.Clone(s.lane.dead), slices.Clone(s.lane.blockAt), slices.Clone(s.lane.blockK)}
	snap.Blk = blkCols{slices.Clone(s.blk.gen), slices.Clone(s.blk.key), slices.Clone(s.blk.dur), slices.Clone(s.blk.group), slices.Clone(s.blk.gid)}
	return snap
}

// End records the end of the trace, with the error that ended it (nil at
// the end of the file).
func (s *Store) End(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended, s.err = true, err
}

// Group names the group of lane l ("(runtime)" while unknown).
func (sn *Snapshot) Group(l int) string {
	if g := sn.Lane.group[l]; g != 0 {
		return sn.Strs[g]
	}
	return "(runtime)"
}

// Blocked is the blocked time of one site.
type Blocked struct {
	Reason, Stack string
	D             time.Duration
	key           uint64
}

// A blockFilter picks the blocks of one group or one goroutine. The zero
// value picks all.
type blockFilter struct {
	group          uint32
	gid            uint64
	byGroup, byGid bool
}

func (f blockFilter) has(group uint32, gid uint64) bool {
	return (!f.byGroup || group == f.group) && (!f.byGid || gid == f.gid)
}

// TopBlocked sums the blocked time of generations [g0, g1] by site,
// largest first: the blocks that ended in them, and with ongoing the
// blocks still going at the end of the trace (counted from the start of
// g0, at most).
func (sn *Snapshot) TopBlocked(g0, g1 int64, from trace.Time, ongoing bool, n int) []Blocked {
	return sn.topBlocked(nil, map[uint64]int64{}, g0, g1, from, ongoing, blockFilter{}, n)
}

// topBlocked is TopBlocked of the blocks f picks. It appends to dst and
// sums in sum, so a caller can reuse both.
func (sn *Snapshot) topBlocked(dst []Blocked, sum map[uint64]int64, g0, g1 int64, from trace.Time, ongoing bool, f blockFilter, n int) []Blocked {
	clear(sum)
	for i, g := range sn.Blk.gen {
		if g >= g0 && g <= g1 && f.has(sn.Blk.group[i], sn.Blk.gid[i]) {
			sum[sn.Blk.key[i]] += sn.Blk.dur[i]
		}
	}
	if ongoing {
		for l, at := range sn.Lane.blockAt {
			if at != 0 && sn.Lane.group[l] != 0 && sn.Strs[sn.Lane.group[l]] != tracerGroup && f.has(sn.Lane.group[l], sn.Lane.gid[l]) {
				sum[sn.Lane.blockK[l]] += int64(sn.Last) - max(at, int64(from))
			}
		}
	}
	out := dst[:0]
	for k, d := range sum {
		out = append(out, Blocked{sn.Strs[k>>32], sn.Strs[uint32(k)], time.Duration(d), k})
	}
	slices.SortFunc(out, func(a, b Blocked) int {
		return cmp.Or(cmp.Compare(b.D, a.D), cmp.Compare(a.Reason, b.Reason), cmp.Compare(a.Stack, b.Stack))
	})
	return out[:min(n, len(out))]
}
