package main

import (
	"context"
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
)

type docFlags struct {
	out, tags, title, serve *string
	verbose                 *bool
}

func newDocFlags() (*flag.FlagSet, *docFlags) {
	fs := flag.NewFlagSet("doc", flag.ContinueOnError)
	f := &docFlags{}
	f.out = fs.String("o", "doc", "output directory")
	f.tags = fs.String("tags", "", "comma-separated build tags")
	f.title = fs.String("title", "", "site title (default: the module path, or Go standard library)")
	f.verbose = fs.Bool("v", false, "print packages that have errors")
	f.serve = fs.String("serve", "", "serve the site on this address, such as localhost:6060, and rebuild it when a file changes")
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
	opt := pkgdoc.Options{Out: *f.out, Title: title, GoVersion: goRelease()}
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
