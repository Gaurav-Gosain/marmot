// marmot-top shows a running program from its execution trace: a strip of
// heap, goroutines, GC and stop-the-world pauses per generation, goroutine
// lanes coloured by state and wait reason, and the stacks that block the
// longest in the selected window.
//
// Usage:
//
//	marmot-top [flags] TRACE          follow a trace file that a program writes
//	marmot-top [flags] -- PROG [ARGS] run PROG with the tracer on and follow it
//
// PROG must be built with MARMOT_TRACE_V2=1 in the environment of marmot
// build. marmot-top runs it with MARMOT_TRACE=v2=DIR/ and writes its output
// to DIR/output.log. Each process writes DIR/trace.N; marmot-top follows
// trace.0, the trace of PROG.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
)

func main() {
	period := flag.Int("period", 250, "generation length in ms for a program that marmot-top runs")
	frames := flag.Int("frames", 480, "generations to keep")
	segs := flag.Int("segs", 0, "goroutine state segments to keep (default: from -mem)")
	mem := flag.Int("mem", 64, "memory limit of marmot-top in MiB: the GC limit, and the segments it keeps")
	once := flag.Bool("once", false, "read the trace file to its end and stop following it")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: marmot-top [flags] TRACE\n       marmot-top [flags] -- PROG [ARGS]\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	args := flag.Args()
	if len(args) == 0 {
		flag.Usage()
		os.Exit(2)
	}
	// A segment takes about 25 bytes in the store and as much in the
	// snapshot of each render; 128 bytes a segment leaves room for the
	// rest (the trace reader holds one generation).
	if *segs == 0 {
		*segs = max(*mem<<20/128, 10000)
	}
	debug.SetMemoryLimit(int64(*mem) << 20)
	st := NewStore(*frames, *segs)
	var exited atomic.Bool
	var cmd *exec.Cmd
	var dir, path, title string
	if dash := os.Args[len(os.Args)-len(args)-1] == "--"; dash {
		d, err := os.MkdirTemp("", "marmot-top-")
		if err != nil {
			fail(err)
		}
		dir, path, title = d, filepath.Join(d, "trace.0"), filepath.Base(args[0])
		out, err := os.Create(filepath.Join(d, "output.log"))
		if err != nil {
			fail(err)
		}
		cmd = exec.Command(args[0], args[1:]...)
		cmd.Stdout, cmd.Stderr = out, out
		cmd.Env = append(os.Environ(), "MARMOT_TRACE=v2="+d+"/")
		if os.Getenv("MARMOT_TRACE_PERIOD") == "" {
			cmd.Env = append(cmd.Env, "MARMOT_TRACE_PERIOD="+strconv.Itoa(*period))
		}
		if err := cmd.Start(); err != nil {
			fail(err)
		}
		go func() { cmd.Wait(); out.Close(); exited.Store(true) }()
	} else {
		path, title = args[0], filepath.Base(args[0])
		if *once {
			exited.Store(true)
		}
	}
	go follow(path, st, exited.Load)
	m := newModel(st, title)
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fail(err)
	}
	if cmd != nil {
		if !exited.Load() {
			cmd.Process.Signal(syscall.SIGINT)
			for i := 0; i < 20 && !exited.Load(); i++ {
				time.Sleep(100 * time.Millisecond)
			}
			if !exited.Load() {
				cmd.Process.Kill()
			}
		}
		fmt.Printf("marmot-top: the trace and the output of %s are in %s\n", title, dir)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "marmot-top:", err)
	os.Exit(1)
}
