package top

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

var (
	framesDir = flag.String("frames", "", "write the ANSI frames at 200x55 and 100x30 to this directory")
	// Not "trace": go test owns -trace and writes its execution trace to the file.
	frameKeys = flag.String("top.keys", "left", "keys pressed before the row selection, space-separated (empty: the default window)")
	tracePath = flag.String("top.trace", "", "frames and benchmarks of this trace instead of the fixture, under marmot top's default -mem 64")
)

// sizes are the screens the frames and the benchmarks use: the wide
// layout and the stacked one.
var sizes = [][2]int{{200, 55}, {100, 30}}

var loaded *Store

// frameStore is the store of the fixture, or of -top.trace with the caps and
// the memory limit marmot top uses by default. A -top.trace store is loaded
// once.
func frameStore() *Store {
	if *tracePath == "" {
		st := NewStore(1000, 1<<20)
		follow(fixture, st, func() bool { return true })
		return st
	}
	if loaded == nil {
		debug.SetMemoryLimit(64 << 20)
		loaded = NewStore(480, 64<<20/128)
		follow(*tracePath, loaded, func() bool { return true })
	}
	return loaded
}

// frameModel is a model in the state of the golden render: the window
// one generation back, main.worker open and selected.
func frameModel(t testing.TB, w, h int) *model {
	title := "fixture"
	if *tracePath != "" {
		title = filepath.Base(*tracePath)
	}
	m := newModel(frameStore(), title)
	m.Update(tickMsg{})
	m.w, m.h = w, h
	for _, k := range strings.Fields(*frameKeys) {
		m.key(k)
	}
	for range 5 {
		m.key("down") // main.worker
	}
	m.key("enter")
	return m
}

// TestFrames writes the frames for screenshots when -frames is set, and
// logs the peak memory of the process.
func TestFrames(t *testing.T) {
	if *framesDir == "" {
		t.Skip("no -frames")
	}
	for _, s := range sizes {
		m := frameModel(t, s[0], s[1])
		p := filepath.Join(*framesDir, fmt.Sprintf("%dx%d.ansi", s[0], s[1]))
		if err := os.WriteFile(p, []byte(m.render()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		for l := range bytes.Lines(b) {
			if bytes.HasPrefix(l, []byte("VmHWM")) || bytes.HasPrefix(l, []byte("VmRSS")) {
				t.Logf("%s", bytes.TrimSpace(l))
			}
		}
	}
}

// BenchmarkRender times a repeated frame (a key or a mouse move) and a
// frame after a new snapshot (the live tick).
func BenchmarkRender(b *testing.B) {
	for _, s := range sizes {
		b.Run(fmt.Sprintf("%dx%d", s[0], s[1]), func(b *testing.B) {
			m := frameModel(b, s[0], s[1])
			m.render()
			b.ReportAllocs()
			for b.Loop() {
				m.render()
			}
		})
		b.Run(fmt.Sprintf("tick-%dx%d", s[0], s[1]), func(b *testing.B) {
			m := frameModel(b, s[0], s[1])
			b.ReportAllocs()
			for b.Loop() {
				m.Update(tickMsg{})
				m.render()
			}
		})
	}
}
