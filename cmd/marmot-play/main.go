// Command marmot-play is the browser playground's compiler: marmot's front end alone, built
// for wasip1/wasm and run in a Web Worker (the docs site's /play). It answers one request
// the way the compile service does (marmot play -json) for the stages the front end can
// make: diagnostics, Go SSA and MLIR. The standard library comes from the export data in
// the bundle deploy/play/bundle makes, so only the program is type-checked.
//
//	marmot-play [-mode dev|O2|release] [-stages ssa,mlir] [-lang mgo] FILE.go
//	marmot-play -complete LINE:COL FILE.go
//
// The ssa stage carries the hovers of FILE (play.Hovers). -complete prints the completions
// at LINE:COL (COL counts bytes) as {"items": [...]}, from a load that tolerates errors.
//
// Environment: MARMOT_ROOT (the bundle's /root), MARMOT_MERGED_GOROOT (its /goroot).
// It is smaller than cmd/marmot (no other commands), which keeps it under the static
// hosting's size limit per file.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
	"github.com/Gaurav-Gosain/marmot/internal/driver"
	"github.com/Gaurav-Gosain/marmot/internal/play"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	fs := flag.NewFlagSet("marmot-play", flag.ContinueOnError)
	mode := fs.String("mode", "dev", "dev, O2 or release")
	stages := fs.String("stages", "ssa,mlir", "the stages, comma separated (ssa, mlir)")
	runMod := fs.Bool("run", false, "for Run in the page: the program's own module for wasip1/wasm (runMlir in the reply) instead of the stages")
	complete := fs.String("complete", "", "LINE:COL: print the completions there instead of compiling")
	lang := fs.String("lang", "", "mgo: FILE is in marmot's Go superset")
	target := fs.String("target", "", "web: FILE is a program for a web page (-target web: a reactor with package web)")
	gomod := fs.String("mod", "", "the program's go.mod: each module it requires comes from its dependency pack in ROOT/packs")
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: marmot-play [-mode M] [-target web] [-mod go.mod] [-stages LIST | -run] FILE.go")
		return 2
	}
	src, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot-play:", err)
		return 1
	}
	root, err := rootdir.Find()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot-play:", err)
		return 2
	}
	if *complete != "" {
		var line, col int
		if _, err := fmt.Sscanf(*complete, "%d:%d", &line, &col); err != nil {
			fmt.Fprintln(os.Stderr, "marmot-play: -complete wants LINE:COL")
			return 2
		}
		items, err := play.Complete(root, string(src), line, col, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot-play:", err)
			return 1
		}
		if items == nil {
			items = []play.Completion{}
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(map[string]any{"items": items}); err != nil {
			return 1
		}
		return 0
	}
	q := &play.Request{Mode: *mode, Source: string(src), Lang: *lang}
	if *gomod != "" {
		b, err := os.ReadFile(*gomod)
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot-play:", err)
			return 1
		}
		q.GoMod = string(b)
	}
	if *stages != "" && !*runMod {
		q.Stages = strings.Split(*stages, ",")
	}
	switch {
	case *target == "web":
		q.Target = "web" // the reply has runMlir as with -run
	case *target != "":
		fmt.Fprintf(os.Stderr, "marmot-play: -target %s: only web\n", *target)
		return 2
	case *runMod:
		q.Target = "wasm"
	}
	srv := play.New(play.Options{Root: root, Run: build, FrontEnd: true})
	res, err := srv.Compile(context.Background(), q)
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot-play:", err)
		return 2
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(res); err != nil {
		fmt.Fprintln(os.Stderr, "marmot-play:", err)
		return 1
	}
	if !res.OK {
		return 1
	}
	return 0
}

// build runs the one marmot command the compile service's front end uses,
// "build [-O 2|-release] -dialect go -emit mlir -o FILE .", in-process, and returns its
// JSON Lines output as marmot build prints it with MARMOT_OUTPUT=json.
var buildMu sync.Mutex

func build(_ context.Context, dir string, args, env []string) ([]byte, error) {
	buildMu.Lock()
	defer buildMu.Unlock()
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		_ = os.Setenv(k, v) // this process does nothing else
	}
	root, err := rootdir.Find()
	if err != nil {
		return nil, err
	}
	cfg := driver.Config{Root: root, Dir: dir, Emit: "exe", Patterns: []string{"."}, AllErrors: true}
	if len(args) == 0 || args[0] != "build" {
		return nil, fmt.Errorf("marmot-play runs only marmot build, not %q", args)
	}
	for i := 1; i < len(args); i++ {
		switch a := args[i]; a {
		case "-O":
			i++
			cfg.OptLevel, cfg.OptSet = args[i], true
		case "-release":
			cfg.Release = true
		case "-dialect":
			i++
			cfg.Dialect = args[i]
		case "-emit":
			i++
			cfg.Emit = args[i]
		case "-o":
			i++
			cfg.Output = args[i]
		case "-target":
			// web only: a program for a web page (the wasip1 reactor of build mode web)
			i++
			if args[i] != "web" {
				return nil, fmt.Errorf("marmot-play: -target %s is not supported here", args[i])
			}
			cfg.Target = args[i]
		case ".":
		default:
			return nil, fmt.Errorf("marmot-play: build flag %s is not supported here", a)
		}
	}
	if !strings.HasPrefix(cfg.Output, "/") && cfg.Output != "" {
		cfg.Output = dir + "/" + cfg.Output
	}
	var out bytes.Buffer
	cfg.Stderr = &out
	rep := &diag.Reporter{Settings: diag.Settings{Mode: diag.ModeJSON}, W: &out, Dir: dir, Command: "build"}
	if _, err := driver.Build(cfg); err != nil {
		rep.Fail(err)
		return out.Bytes(), err
	}
	return out.Bytes(), nil
}
