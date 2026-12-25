package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/driver"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// install-std: compiles the standard library once, so a program's first dev
// build links std at -O 2 instead of compiling it at tier 0. A program that
// imports every std package is built in dev mode with MARMOT_TIER1=sync: the
// build caches the std modules, and the tier 1 runner, which the build waits
// for, caches their -O2 objects. Later dev builds find them by the same keys:
// a module's key is its package's sources, its dependencies' API and the
// configuration, and the program flags (driver progFlags: does any package
// of the program look up methods by name or call through reflect). The
// all-std program has both flags (text/template, net/rpc), so its modules
// serve only programs that have them too. A second program of the std
// packages whose imports have neither fact has neither flag, and its modules
// serve the other programs that have package reflect (fmt imports it). The
// flags also say whether the program has package reflect, so a third program,
// of the packages whose imports do not reach reflect, serves the programs
// without it: a program that imports nothing still links runtime. The first
// build writes the facts for these choices (driver.StdFactsEnv). Measured on
// linux/amd64 with two programs: 170 packages in 32 s and 193 MB of cache;
// tuios's first dev build then takes 233 of its 506 modules from it (21.3 s
// and 137 MB instead of 24.2 s and 157 MB).

// stdSkip are the std packages a program cannot import here: internal and
// vendored packages, commands, and packages of other platforms or tools.
var stdSkip = regexp.MustCompile(`(^|/)(internal|vendor)(/|$)|^cmd/|^syscall/js$|^plugin$|^runtime/(cgo|race|msan|asan)$|^testing/|^log/syslog$`)

func cmdInstallStd(args []string) int {
	rc := installStd(args)
	// A run for the host target that ends well marks the toolchain as
	// installed, so the automatic background run (driver stdauto.go) does
	// not start it again. A failed or killed automatic run keeps the "wait"
	// its starter wrote.
	if rc == 0 && !hasTarget(args) {
		if root, err := rootdir.Find(); err == nil {
			m := driver.StdAutoMarker(root)
			werr := os.MkdirAll(filepath.Dir(m), 0o755)
			if werr == nil {
				werr = driver.WriteStdAutoMarker(m, true)
			}
			if werr != nil {
				fmt.Fprintln(os.Stderr, "marmot: install-std:", werr)
			}
		}
	}
	return rc
}

// hasTarget reports whether install-std's arguments name a target.
func hasTarget(args []string) bool {
	for _, a := range args {
		if a := strings.TrimLeft(a, "-"); a == "target" || strings.HasPrefix(a, "target=") {
			return true
		}
	}
	return false
}

func installStd(args []string) int {
	target := ""
	for i := 0; i < len(args); i++ {
		switch a := strings.TrimLeft(args[i], "-"); {
		case a == "target" && i+1 < len(args):
			target = args[i+1]
			i++
		case strings.HasPrefix(a, "target="):
			target = strings.TrimPrefix(a, "target=")
		default:
			return usageError("install-std", fmt.Errorf("unknown argument %q (want -target GOOS/GOARCH)", args[i]))
		}
	}
	root, err := rootdir.Find()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 1
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 1
	}
	// The program lives in the cache: its MLIR and objects are what this
	// command is for, and its directory is rewritten on every run.
	dir := filepath.Join(root, "build", "cache", "install-std")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "marmot:", err)
		return 1
	}
	list := exec.Command("go", "list", "std")
	list.Dir = dir
	if target != "" {
		if goos, goarch, ok := strings.Cut(target, "/"); ok {
			list.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch)
		}
	}
	out, err := list.Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "marmot: go list std:", err)
		return 1
	}
	var all []string
	for p := range strings.FieldsSeq(string(out)) {
		if !stdSkip.MatchString(p) {
			all = append(all, p)
		}
	}
	start := time.Now()
	facts := filepath.Join(dir, "facts.json")
	_ = os.Remove(facts)
	fmt.Printf("install-std: compiling %d std packages (dev, tier 1 at -O 2)\n", len(all))
	if err := buildStd(self, dir, target, all, driver.StdFactsEnv+"="+facts); err != nil {
		fmt.Fprintln(os.Stderr, "marmot: install-std:", err)
		return 1
	}
	if fs, err := driver.ReadStdFacts(facts); err != nil {
		fmt.Fprintln(os.Stderr, "marmot: install-std: no package facts, so no program without reflect lookups:", err)
	} else {
		for _, s := range []struct {
			dir, what string
			pkgs      []string
		}{
			{dir + "-plain", "without method lookups or reflect calls", plainStd(all, fs)},
			{dir + "-noreflect", "that do not import reflect", noReflectStd(all, fs)},
		} {
			if len(s.pkgs) == 0 {
				continue
			}
			fmt.Printf("install-std: compiling %d std packages %s\n", len(s.pkgs), s.what)
			if err := buildStd(self, s.dir, target, s.pkgs); err != nil {
				fmt.Fprintln(os.Stderr, "marmot: install-std:", err)
				return 1
			}
		}
	}
	size, files := driver.CacheSize(root)
	fmt.Printf("install-std: done in %.1f s; cache %.1f MB in %d files\n", time.Since(start).Seconds(), float64(size)/(1<<20), files)
	return 0
}

// buildStd builds, in dir, a program that imports pkgs, in dev mode with
// MARMOT_TIER1=sync, for its cached modules and objects, and removes the
// executable. env is added to the build's environment.
func buildStd(self, dir, target string, pkgs []string, env ...string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var src strings.Builder
	src.WriteString("// Generated by marmot install-std: std packages, for their cached objects.\npackage main\n\nimport (\n")
	for _, p := range pkgs {
		fmt.Fprintf(&src, "\t_ %q\n", p)
	}
	src.WriteString(")\n\nfunc main() {}\n")
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module marmotstd\n\ngo 1.24\n"), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src.String()), 0o644); err != nil {
		return err
	}
	bargs := []string{"build", "-o", filepath.Join(dir, "allstd")}
	if target != "" {
		bargs = append(bargs, "-target", target)
	}
	bargs = append(bargs, ".")
	build := exec.Command(self, bargs...)
	build.Dir = dir
	build.Env = append(append(os.Environ(), "MARMOT_TIER1=sync"), env...)
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, "allstd")) // only its objects are wanted
	return nil
}

// plainStd returns the packages of pkgs whose import closure has no package
// that looks up methods by name or calls through reflect (facts from the
// all-std build). A program of them has the program flags ke=false
// rc=false. A package without facts counts as having them.
func plainStd(pkgs []string, facts map[string]driver.StdFact) []string {
	return closureWithout(pkgs, facts, func(_ string, f driver.StdFact) bool {
		return f.MethodLookup || f.ReflectCall
	})
}

// noReflectStd returns the packages of plainStd whose import closure does not
// have package reflect either. A program of them has the program flags
// ke=false rc=false hr=false.
func noReflectStd(pkgs []string, facts map[string]driver.StdFact) []string {
	return closureWithout(pkgs, facts, func(p string, f driver.StdFact) bool {
		return p == "reflect" || f.MethodLookup || f.ReflectCall
	})
}

// closureWithout returns the packages of pkgs whose import closure, themselves
// included, has no package that bad reports. A package without facts is bad.
func closureWithout(pkgs []string, facts map[string]driver.StdFact, bad func(string, driver.StdFact) bool) []string {
	memo := map[string]bool{} // path -> the closure has a bad package
	var has func(string) bool
	has = func(p string) bool {
		if v, ok := memo[p]; ok {
			return v
		}
		memo[p] = true // cycle guard; import cycles do not occur
		f, ok := facts[p]
		v := !ok || bad(p, f)
		for _, d := range f.Imports {
			if v {
				break
			}
			v = has(d)
		}
		memo[p] = v
		return v
	}
	var out []string
	for _, p := range pkgs {
		if !has(p) {
			out = append(out, p)
		}
	}
	return out
}
