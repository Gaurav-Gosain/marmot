package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
	"github.com/Gaurav-Gosain/marmot/internal/top"
)

type topFlags struct {
	period, frames, segs, mem *int
	once                      *bool
}

func newTopFlags() (*flag.FlagSet, *topFlags) {
	fs := flag.NewFlagSet("top", flag.ContinueOnError)
	f := &topFlags{}
	f.mem = fs.Int("mem", 64, "memory limit of marmot top in MiB: the GC limit, and the lane segments it keeps")
	f.frames = fs.Int("frames", 480, "generations to keep")
	f.segs = fs.Int("segs", 0, "lane segments to keep (default: from -mem)")
	f.period = fs.Int("period", 250, "generation length in ms for a program that marmot top runs")
	f.once = fs.Bool("once", false, "read the trace file to its end and stop following it")
	return fs, f
}

const topUsage = "marmot top [flags] TRACE | marmot top [flags] -- PROGRAM [arguments]"

// cmdTop implements marmot top: a live view of a program from its
// execution trace (internal/top).
func cmdTop(args []string) int {
	fs, tf := newTopFlags()
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		return usageError("top", err)
	}
	rest := fs.Args()
	// flag stops at "--" and drops it: PROGRAM follows it. With no flags
	// and no "--", rest is all of args.
	i := len(args) - len(rest)
	run := len(rest) > 0 && i > 0 && args[i-1] == "--"
	rep := (outputFlags{}).reporter("top")
	if len(rest) == 0 || !run && len(rest) > 1 {
		return argError(rep, "top", topUsage, rest, "TRACE")
	}
	cfg := top.Config{Period: *tf.period, Frames: *tf.frames, Segs: *tf.segs, Mem: *tf.mem, Once: *tf.once, Run: run, Args: rest}
	if !diag.IsTerminal(os.Stdout) {
		cfg.Plain = os.Stdout // one frame as text, for pipes and agents
	}
	dir, err := top.Main(cfg)
	if dir != "" {
		fmt.Printf("marmot top: the trace and the output of %s are in %s\n", rest[0], dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot top:", err)
		return 1
	}
	return 0
}
