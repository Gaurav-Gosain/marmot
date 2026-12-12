package top

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/exp/trace"
)

var update = flag.Bool("update", false, "rewrite testdata/render-*.golden")

// testdata/fixture.trace: testdata/fixture built by marmot with
// MARMOT_TRACE_V2=1 and run with MARMOT_TRACE=v2=PATH and
// MARMOT_TRACE_PERIOD=100.
const fixture = "testdata/fixture.trace"

func load(t *testing.T, frames, segs int) *Store {
	t.Helper()
	st := NewStore(frames, segs)
	follow(fixture, st, func() bool { return true })
	if s := st.Snapshot(); s.Err != nil || !s.Ended {
		t.Fatalf("follow: ended %v, error %v", s.Ended, s.Err)
	}
	return st
}

// The fixture gives generations with heap, goroutines and blocked time.
func TestFixture(t *testing.T) {
	s := load(t, 1000, 1<<20).Snapshot()
	if len(s.Frames) < 3 {
		t.Fatalf("%d generations, want at least 3", len(s.Frames))
	}
	var heap, gs bool
	for _, f := range s.Frames {
		heap = heap || f.Heap > 0
		gs = gs || f.Goroutines >= 4
	}
	if !heap || !gs {
		t.Errorf("no heap metric (%v) or no generation with 4 goroutines (%v)", heap, gs)
	}
	top := s.TopBlocked(s.Frames[0].Gen, s.Frames[len(s.Frames)-1].Gen, 0, false, 5)
	reasons := map[cat]bool{}
	for _, b := range top {
		reasons[reasonCat(b.Reason)] = true
	}
	if !reasons[catChan] || !reasons[catSync] {
		t.Errorf("top blocked sites: %v, want a channel wait and a mutex wait", top)
	}
	groups := map[string]int{}
	for l := range s.Lane.gid {
		groups[s.Group(l)]++
	}
	found := false
	for g, n := range groups {
		if strings.HasPrefix(g, "main.worker") && n >= 4 {
			found = true
		}
	}
	if !found {
		t.Errorf("no group of 4 goroutines started in main.worker: %v", groups)
	}
}

// The caps bound the frames and the segments.
func TestCaps(t *testing.T) {
	st := load(t, 2, 40)
	s := st.Snapshot()
	if len(s.Frames) > 3 || s.Dropped == 0 {
		t.Errorf("%d frames kept (cap 2 plus the one in progress), %d dropped", len(s.Frames), s.Dropped)
	}
	if n := len(s.Seg.from); n > 80 {
		t.Errorf("%d segments kept, cap 40 (80 inside one generation)", n)
	}
	if n := len(s.Lane.gid); n > 80 {
		t.Errorf("%d goroutines kept with 40 segments", n)
	}
}

// Over the segment cap the frames stay, and the lanes start later: the
// strip keeps its history.
func TestSegCapKeepsFrames(t *testing.T) {
	whole := load(t, 1000, 1<<20).Snapshot()
	s := load(t, 1000, 40).Snapshot()
	if len(s.Frames) != len(whole.Frames) || s.Dropped != 0 {
		t.Errorf("segment cap 40: %d frames (%d dropped), want all %d", len(s.Frames), s.Dropped, len(whole.Frames))
	}
	if s.LaneGen == 0 || s.LaneGen > s.Frames[len(s.Frames)-1].Gen {
		t.Errorf("segment cap 40: lanes from gen %d of %d", s.LaneGen, len(s.Frames))
	}
	for _, g := range s.Blk.gen {
		if g < s.LaneGen {
			t.Fatalf("a block of gen %d is kept, lanes start at %d", g, s.LaneGen)
		}
	}
}

// The default window starts at the first generation with lanes. Moving
// left or setting the width shows the older frames.
func TestWindowFromLaneGen(t *testing.T) {
	st := load(t, 1000, 40)
	m := newModel(st, "t")
	m.Update(tickMsg{})
	lg := m.snap.LaneGen
	if lg <= m.snap.Dropped+1 {
		t.Fatalf("lanes from gen %d: the cap does not move them", lg)
	}
	if w := m.window(); w[0].Gen < lg {
		t.Errorf("default window starts at gen %d, lanes at %d", w[0].Gen, lg)
	}
	m.key("L")
	if w := m.window(); w[0].Gen >= lg {
		t.Errorf("after L the window is gens %d-%d, want it to reach before gen %d", w[0].Gen, w[len(w)-1].Gen, lg)
	}
	m2 := newModel(st, "t")
	m2.Update(tickMsg{})
	m2.key("left")
	if w := m2.window(); w[0].Gen >= lg {
		t.Errorf("after left the window is gens %d-%d, want it to reach before gen %d", w[0].Gen, w[len(w)-1].Gen, lg)
	}
}

// A trace read while it is written gives the same generations as the
// whole file.
func TestTail(t *testing.T) {
	whole := load(t, 1000, 1<<20).Snapshot()
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "trace")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	var done atomic.Bool
	st := NewStore(1000, 1<<20)
	end := make(chan struct{})
	go func() { follow(path, st, done.Load); close(end) }()
	for i := 0; i < len(data); i += 997 {
		f.Write(data[i:min(i+997, len(data))])
		time.Sleep(time.Millisecond)
	}
	f.Close()
	done.Store(true)
	select {
	case <-end:
	case <-time.After(10 * time.Second):
		t.Fatal("follow did not end after the writer ended")
	}
	s := st.Snapshot()
	if s.Err != nil || len(s.Frames) != len(whole.Frames) || s.Events != whole.Events {
		t.Errorf("tail: %d generations, %d events, error %v; whole file: %d, %d", len(s.Frames), s.Events, s.Err, len(whole.Frames), whole.Events)
	}
}

// The screen at each size matches testdata/render-WxH.golden (go test
// -update rewrites it), every line is the width of the screen, and the
// encoded frame shows the same text as the plain one.
func TestRender(t *testing.T) {
	for _, s := range sizes {
		t.Run(fmt.Sprintf("%dx%d", s[0], s[1]), func(t *testing.T) {
			m := frameModel(t, s[0], s[1])
			m.draw()
			out := string(m.cv.plain())
			lines := strings.Split(out, "\n")
			enc := strings.Split(ansi.Strip(string(m.cv.ansi())), "\n")
			if len(enc) != s[1] || len(lines) != s[1] {
				t.Fatalf("%d encoded lines and %d plain lines, want %d", len(enc), len(lines), s[1])
			}
			for i, l := range enc {
				if w := ansi.StringWidth(l); w != s[0] {
					t.Errorf("line %d is %d wide, want %d: %q", i+1, w, s[0], l)
				}
				if strings.TrimRight(l, " ") != lines[i] {
					t.Errorf("line %d encodes as %q, plain %q", i+1, l, lines[i])
				}
			}
			golden := fmt.Sprintf("testdata/render-%dx%d.golden", s[0], s[1])
			if *update {
				os.WriteFile(golden, []byte(out), 0o644)
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if out != string(want) {
				t.Errorf("render differs from %s (go test -update rewrites it):\n%s", golden, out)
			}
		})
	}
}

// Stack names start at the program's own code: main, or a module path
// with a dot in its first element; not the standard library and not the
// wrappers of go statements.
func TestUserFunc(t *testing.T) {
	for fn, want := range map[string]bool{
		"main.worker":                      true,
		"main.main$thunk1":                 false,
		"github.com/a/b.(*T).Run":          true,
		"example.com/x.F.gowrap1":          false,
		"sync.(*Mutex).Lock":               false,
		"internal/poll.(*FD).Read":         false,
		"runtime.gopark":                   false,
		"golang.org/x/exp/trace.NewReader": true,
		"":                                 false,
	} {
		if got := userFunc(fn); got != want {
			t.Errorf("userFunc(%q) = %v, want %v", fn, got, want)
		}
	}
}

// A goroutine still blocked at the end counts in the window that ends
// now: an hour-long block is the top site there, and not in an older one.
func TestOngoingBlocks(t *testing.T) {
	s := load(t, 1000, 1<<20).Snapshot()
	last := s.Frames[len(s.Frames)-1]
	l := -1
	for i := range s.Lane.gid {
		if strings.HasPrefix(s.Group(i), "main.worker") {
			l = i
		}
	}
	if l < 0 {
		t.Fatal("no main.worker goroutine")
	}
	clear(s.Lane.blockAt) // only the planted block is ongoing
	s.Strs = append(s.Strs, "sleep", "main.idle:1")
	s.Lane.blockAt[l] = int64(last.Start)
	s.Lane.blockK[l] = blockKey(uint32(len(s.Strs)-2), uint32(len(s.Strs)-1))
	s.Last = last.Start + trace.Time(time.Hour)
	if top := s.TopBlocked(last.Gen, last.Gen, last.Start, true, 3); len(top) == 0 || top[0].Stack != "main.idle:1" || top[0].D != time.Hour {
		t.Errorf("top sites with an hour-long ongoing block: %v", top)
	}
	if top := s.TopBlocked(last.Gen, last.Gen, last.Start, false, 3); len(top) > 0 && top[0].Stack == "main.idle:1" {
		t.Errorf("the ongoing block counts in a window that does not end now: %v", top)
	}
}
