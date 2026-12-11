package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
	"github.com/Gaurav-Gosain/marmot/internal/driver"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// cmdRuntime implements marmot runtime add [-libc musl] GOOS/GOARCH and
// marmot runtime list: the runtime core library (runtime/core, C) of a
// target, which a cross build links. marmot sysroot add runs add for its
// target.
func cmdRuntime(args []string) int {
	usage := func(msg string, help ...string) int {
		help = append(help, "the usage is `marmot runtime add [-libc musl] GOOS/GOARCH` or `marmot runtime list`; the targets are the host, "+strings.Join(driver.RuntimeTargets, ", "))
		return (outputFlags{}).reporter("runtime").Usage(msg, help...)
	}
	if len(args) == 0 {
		return usage("missing subcommand `add` or `list`")
	}
	switch args[0] {
	case "add", "list":
	default:
		var help []string
		if c := diag.Closest(args[0], []string{"add", "list"}); c != "" {
			help = append(help, "the closest subcommand is `"+c+"`")
		}
		return usage("unknown subcommand `"+args[0]+"` of `marmot runtime`", help...)
	}
	root, err := rootdir.Find()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 2
	}
	if args[0] == "list" {
		if len(args) > 1 {
			return usage("unexpected argument `" + args[1] + "`")
		}
		host := runtime.GOOS + "/" + runtime.GOARCH
		show := func(target string, musl bool) {
			goos, goarch, _ := strings.Cut(target, "/")
			name, add := target, target
			if musl {
				name, add = target+" musl", "-libc musl "+target
			}
			if driver.RuntimeInstalled(root, goos, goarch, musl) {
				fmt.Printf("%-18s %s\n", name, driver.RuntimeDir(root, goos, goarch, musl))
			} else {
				fmt.Printf("%-18s not installed (marmot runtime add %s)\n", name, add)
			}
		}
		show(host, false)
		for _, t := range driver.RuntimeTargets {
			if t != host {
				show(t, false)
			}
			if strings.HasPrefix(t, "linux/") {
				show(t, true)
			}
		}
		return 0
	}
	musl := false
	if len(args) >= 3 && args[1] == "-libc" {
		switch args[2] {
		case "musl":
			musl = true
		case "glibc":
		default:
			fmt.Fprintf(os.Stderr, "marmot runtime: -libc %s: glibc (the default) or musl\n", args[2])
			return 2
		}
		args = append(args[:1], args[3:]...)
	}
	if len(args) < 2 {
		return usage("missing argument `GOOS/GOARCH`")
	}
	if len(args) > 2 {
		return usage("unexpected argument `" + args[2] + "`")
	}
	goos, goarch, ok := strings.Cut(args[1], "/")
	if !ok {
		return usage("`" + args[1] + "` is not a GOOS/GOARCH target")
	}
	dir, err := driver.RuntimeAdd(root, goos, goarch, musl, func(s string) { fmt.Fprintln(os.Stderr, s) })
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot runtime:", err)
		return 1
	}
	fmt.Printf("%s%s: runtime in %s\n", args[1], map[bool]string{true: " musl"}[musl], dir)
	return 0
}
