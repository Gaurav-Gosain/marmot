package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Gaurav-Gosain/marmot/internal/pkgdoc"
	"github.com/Gaurav-Gosain/marmot/internal/play"
)

type docFlags struct {
	out, tags, title, serve *string
	verbose                 *bool
	examples                examplesFlag
	jobs                    *int
	play, playPkgs          *string
}

// examplesFlag is -examples: alone it selects every package, and
// -examples=PATTERNS the packages that match the comma-separated patterns.
type examplesFlag struct {
	on       bool
	patterns []string
}

func (e *examplesFlag) String() string {
	if e == nil || !e.on {
		return "false"
	}
	if len(e.patterns) == 0 {
		return "true"
	}
	return strings.Join(e.patterns, ",")
}

func (e *examplesFlag) Set(s string) error {
	switch s {
	case "true":
		e.on, e.patterns = true, nil
	case "false", "":
		e.on, e.patterns = false, nil
	default:
		e.on, e.patterns = true, strings.Split(s, ",")
	}
	return nil
}

func (e *examplesFlag) IsBoolFlag() bool { return true }

func newDocFlags() (*flag.FlagSet, *docFlags) {
	fs := flag.NewFlagSet("doc", flag.ContinueOnError)
	f := &docFlags{}
	f.out = fs.String("o", "doc", "output directory")
	f.tags = fs.String("tags", "", "comma-separated build tags")
	f.title = fs.String("title", "", "site title (default: the module path, or Go standard library)")
	f.verbose = fs.Bool("v", false, "print packages that have errors")
	fs.Var(&f.examples, "examples", "build the examples that are complete programs to WebAssembly, so their pages can run them; -examples=PATTERNS builds them only for the matching packages")
	f.jobs = fs.Int("j", 4, "examples built at a time")
	f.serve = fs.String("serve", "", "serve the site on this address, such as localhost:6060, and rebuild it when a file changes")
	f.play = fs.String("play", "", "link each example that is a complete program to the playground at this URL, such as /play")
	f.playPkgs = fs.String("play-pkgs", "", "comma-separated patterns of the packages outside the standard library that the playground can import")
	return fs, f
}

// cmdDoc implements marmot doc: it writes a static documentation site for
// the named packages, with a markdown page per package, llms.txt and a
// JSON index for agents.
func cmdDoc(args []string) int {
	flags, f := newDocFlags()
	flags.SetOutput(io.Discard)
	if err := flags.Parse(args); err != nil {
		return usageError("doc", err)
	}
	patterns := flags.Args()
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot doc:", err)
		return 1
	}
	cfg := pkgdoc.LoadConfig{Dir: wd, Patterns: patterns}
	if *f.tags != "" {
		cfg.Tags = strings.Split(*f.tags, ",")
	}
	if *f.verbose {
		cfg.Log = func(format string, args ...any) { fmt.Fprintf(os.Stderr, "marmot doc: "+format+"\n", args...) }
	}
	pkgs, err := pkgdoc.Load(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot doc:", err)
		return 1
	}
	if len(pkgs) == 0 {
		fmt.Fprintln(os.Stderr, "marmot doc: no packages to document")
		return 1
	}
	title := *f.title
	if title == "" {
		title = "Go standard library"
		for _, p := range pkgs {
			if p.Module != "std" {
				title = p.Module
				break
			}
		}
	}
	opt := pkgdoc.Options{Out: *f.out, Title: title, GoVersion: goRelease(), PlayURL: *f.play}
	if *f.playPkgs != "" {
		opt.PlayFor = pkgdoc.MatchPackages(wd, strings.Split(*f.playPkgs, ","))
	}
	if f.examples.on {
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintln(os.Stderr, "marmot doc:", err)
			return 1
		}
		opt.Build = exampleBuilder(exe)
		opt.Run = play.RunAssets()
		opt.BuildID = buildID(exe)
		opt.Jobs = *f.jobs
		if len(f.examples.patterns) > 0 {
			opt.ExamplesFor = pkgdoc.MatchPackages(wd, f.examples.patterns)
		}
		if d, err := os.UserCacheDir(); err == nil {
			opt.CacheDir = filepath.Join(d, "marmot", "doc-examples")
		}
	}
	if *f.serve != "" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := pkgdoc.Serve(ctx, *f.serve, cfg, opt, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "marmot doc:", err)
			return 1
		}
		return 0
	}
	if err := pkgdoc.Generate(pkgs, opt); err != nil {
		fmt.Fprintln(os.Stderr, "marmot doc:", err)
		return 1
	}
	n := len(pkgs)
	s := "s"
	if n == 1 {
		s = ""
	}
	fmt.Printf("marmot doc: wrote %d package%s to %s\n", n, s, filepath.Join(*f.out, "index.html"))
	return 0
}

// exampleBuilder builds an example program with this marmot for
// wasip1/wasm, the target the pages run.
func exampleBuilder(exe string) pkgdoc.Builder {
	return func(ctx context.Context, dir string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, exe, "build", "-target", "wasip1/wasm", "-o", "example.wasm", ".")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "MARMOT_OUTPUT=plain", "GOWORK=off", "GOFLAGS=-mod=mod")
		out, err := cmd.CombinedOutput()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg == "" {
				msg = err.Error()
			}
			return nil, errors.New(msg)
		}
		return os.ReadFile(filepath.Join(dir, "example.wasm"))
	}
}

// buildID names this marmot binary for the example cache: its version,
// size and modification time.
func buildID(exe string) string {
	id := version
	if fi, err := os.Stat(exe); err == nil {
		id += fmt.Sprintf(" %d %d", fi.Size(), fi.ModTime().UnixNano())
	}
	return id
}

// goRelease is the release of the go command, such as go1.27.4, without
// experiment suffixes.
func goRelease() string {
	out, err := exec.Command("go", "env", "GOVERSION").Output()
	if err != nil {
		return ""
	}
	v := strings.TrimSpace(string(out))
	if i := strings.IndexAny(v, " -"); i >= 0 {
		v = v[:i]
	}
	return v
}
