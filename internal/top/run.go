// Package top is marmot top: a live terminal view of a running program
// from its execution trace. It shows a strip of heap, goroutines, GC and
// stop-the-world pauses per generation, goroutine lanes coloured by state
// and wait reason, and the stacks that block the longest in the selected
// window.
package top

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Config is what marmot top runs.
type Config struct {
	Period int // generation length in ms for a program that top runs
	Frames int // generations to keep
	Segs   int // goroutine state segments to keep; 0 derives it from Mem
	Mem    int // memory limit in MiB
	Once   bool
	// Run is true for marmot top -- PROG ARGS: Args is the program and its
	// arguments. Otherwise Args[0] is a trace file.
	Run  bool
	Args []string
	// Plain, when set, gets one frame as text instead of the live view: the
	// whole trace of a file (as with Once), or of the program run to its
	// end. For output that is not a terminal.
	Plain io.Writer
}

// Main runs the viewer until the user quits. For a program that it runs,
// it returns the directory with the program's trace and output.
func Main(cfg Config) (dir string, err error) {
	// A segment takes about 25 bytes in the store and as much in the
	// snapshot of each render; 128 bytes a segment leaves room for the
	// rest (the trace reader holds one generation).
	if cfg.Segs == 0 {
		cfg.Segs = max(cfg.Mem<<20/128, 10000)
	}
	debug.SetMemoryLimit(int64(cfg.Mem) << 20)
	st := NewStore(cfg.Frames, cfg.Segs)
	var exited atomic.Bool
	var cmd *exec.Cmd
	var path, title string
	if cfg.Run {
		d, err := os.MkdirTemp("", "marmot-top-")
		if err != nil {
			return "", err
		}
		dir, path, title = d, filepath.Join(d, "trace.0"), filepath.Base(cfg.Args[0])
		out, err := os.Create(filepath.Join(d, "output.log"))
		if err != nil {
			return "", err
		}
		cmd = exec.Command(cfg.Args[0], cfg.Args[1:]...)
		cmd.Stdout, cmd.Stderr = out, out
		cmd.Env = append(os.Environ(), "MARMOT_TRACE=v2="+d+"/")
		if os.Getenv("MARMOT_TRACE_PERIOD") == "" {
			cmd.Env = append(cmd.Env, "MARMOT_TRACE_PERIOD="+strconv.Itoa(cfg.Period))
		}
		if err := cmd.Start(); err != nil {
			out.Close()
			return dir, fmt.Errorf("cannot start %s: %w", cfg.Args[0], err)
		}
		go func() { cmd.Wait(); out.Close(); exited.Store(true) }()
	} else {
		path, title = cfg.Args[0], filepath.Base(cfg.Args[0])
		if cfg.Once || cfg.Plain != nil {
			exited.Store(true)
		}
	}
	if cfg.Plain != nil {
		follow(path, st, exited.Load)
		return dir, plain(cfg.Plain, st, title, cfg.Args[0])
	}
	go follow(path, st, exited.Load)
	_, err = tea.NewProgram(newModel(st, title)).Run()
	if cmd != nil && !exited.Load() {
		cmd.Process.Signal(syscall.SIGINT)
		for i := 0; i < 20 && !exited.Load(); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if !exited.Load() {
			cmd.Process.Kill()
		}
	}
	return dir, err
}

// plain writes the last frame of st as text: the window of the last
// generations, with no colour.
func plain(w io.Writer, st *Store, title, prog string) error {
	m := newModel(st, title)
	m.Update(tickMsg{})
	if err := m.snap.Err; err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s wrote no trace: build it with MARMOT_TRACE_V2=1", prog)
		}
		return err
	}
	_, err := fmt.Fprintln(w, ansi.Strip(m.render()))
	return err
}
