// Command stdobj makes the browser playground's prebuilt standard library for Run: the
// objects of every package the playground offers (deploy/play/bundle.Packages and their
// dependencies), compiled for wasip1/wasm by marmot in one mode, in one archive, with the
// runtime's librtcore.a beside it. In the page, the program's own package is compiled by the
// backend and linked with these by wasm-ld; the linker takes from the archive only the
// packages the program uses.
//
//	go run ./deploy/play/stdobj -marmot build/bin/marmot -mode dev -o out/
//
// The objects come from a separate compilation build of a program that imports every package
// (so the program flags are those of the largest program: methods kept for reflection), with
// tier 1 off, so they are the tier 0 objects the page's backend makes too. The build must be
// incremental (separate compilation, as the page's front end): with -nocache marmot compiles
// the whole program at once and drops the methods that program does not use, and a program
// that uses one of them then calls a wrong function. Give it a root (-root) with an empty
// build/cache.
//
// With -web the program is built with -target web (a reactor, build mode web) and also imports
// the host packages (web, web/wgpu, web/webgl): the archive web-MODE.a is the standard
// library and those packages for a program for a web page. With -pack NAME the program also
// imports what -src imports outside the standard library, with -src's go.mod and go.sum: the
// archive pack-NAME-MODE.a is the standard library and those modules' packages, built as one
// program, which the page links in place of std-MODE.a (a dependency pack, deploy/play/pack).
//
// With -simd the build has MARMOT_WASM_SIMD=1 (v128 instructions), and the archive name gets
// -simd before .a (std-MODE-simd.a): the page links it for a build with simd (build.js).
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// packages: keep in step with deploy/play/bundle.
var packages = strings.Fields(`
	bufio bytes cmp container/heap container/list container/ring context crypto/md5
	crypto/sha256 encoding/base64 encoding/binary encoding/csv encoding/hex encoding/json
	errors fmt hash/crc32 hash/fnv io iter maps math math/big math/bits math/cmplx math/rand
	math/rand/v2 os path reflect regexp runtime slices sort strconv strings sync sync/atomic
	text/tabwriter text/template time unicode unicode/utf16 unicode/utf8 unique`)

func main() {
	marmot := flag.String("marmot", "marmot", "the marmot command")
	root := flag.String("root", "", "MARMOT_ROOT (default: marmot's own)")
	mode := flag.String("mode", "dev", "build mode: dev or O2")
	out := flag.String("o", "play-std", "output directory")
	llvmBin := flag.String("llvm", "", "directory with llvm-ar and llvm-nm (default: on PATH)")
	web := flag.Bool("web", false, "build for -target web, with the host packages: web-MODE.a")
	pack := flag.String("pack", "", "NAME: also the modules a program imports (-src, -mod, -sum): pack-NAME-MODE.a")
	prog := flag.String("src", "", "with -pack: the program, whose imports outside the standard library go in")
	gomod := flag.String("mod", "", "with -pack: its go.mod")
	gosum := flag.String("sum", "", "with -pack: its go.sum")
	simd := flag.Bool("simd", false, "build with MARMOT_WASM_SIMD=1: std-MODE-simd.a")
	flag.Parse()
	tool := func(n string) string {
		if *llvmBin != "" {
			return filepath.Join(*llvmBin, n)
		}
		return n
	}
	dir, err := os.MkdirTemp("", "play-stdobj-")
	check(err)
	defer os.RemoveAll(dir)
	var src bytes.Buffer
	src.WriteString("package main\n\nimport (\n")
	all := packages
	if *web {
		all = append(hostPackages, packages...)
	}
	modFile, sumFile := []byte("module play\n\ngo 1.24\n"), []byte(nil)
	if *pack != "" {
		if *prog == "" || *gomod == "" {
			fail(fmt.Errorf("-pack needs -src and -mod"))
		}
		f, err := parser.ParseFile(token.NewFileSet(), *prog, nil, parser.ImportsOnly)
		check(err)
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			if strings.Contains(strings.Split(p, "/")[0], ".") {
				all = append(all, p)
			}
		}
		modFile, err = os.ReadFile(*gomod)
		check(err)
		if *gosum != "" {
			sumFile, err = os.ReadFile(*gosum)
			check(err)
		}
	}
	for _, p := range all {
		fmt.Fprintf(&src, "\t_ %q\n", p)
	}
	src.WriteString(")\n\nfunc main() {}\n")
	check(os.WriteFile(filepath.Join(dir, "main.go"), src.Bytes(), 0o644))
	check(os.WriteFile(filepath.Join(dir, "go.mod"), modFile, 0o644))
	if sumFile != nil {
		check(os.WriteFile(filepath.Join(dir, "go.sum"), sumFile, 0o644))
	}
	// -trimpath: the archive is published; no directory of this machine in it
	args := []string{"build", "-target", "wasip1/wasm", "-trimpath", "-work", "-v", "-o", filepath.Join(dir, "prog.wasm")}
	name := "std-" + *mode + ".a"
	if *web {
		args = []string{"build", "-target", "web", "-trimpath", "-work", "-v", "-o", filepath.Join(dir, "web")}
		name = "web-" + *mode + ".a"
	}
	if *pack != "" {
		name = "pack-" + *pack + "-" + *mode + ".a"
	}
	if *simd {
		name = strings.TrimSuffix(name, ".a") + "-simd.a"
	}
	switch *mode {
	case "dev":
	case "O2":
		args = append(args, "-O", "2")
	default:
		fail(fmt.Errorf("-mode %q: dev or O2", *mode))
	}
	cmd := exec.Command(*marmot, append(args, ".")...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "MARMOT_TIER1=0", "MARMOT_OUTPUT=plain", "CGO_ENABLED=0", "MARMOT_WASM_SIMD=0")
	if *simd {
		cmd.Env = append(cmd.Env, "MARMOT_WASM_SIMD=1")
	}
	if *root != "" {
		cmd.Env = append(cmd.Env, "MARMOT_ROOT="+*root)
	}
	log, err := cmd.CombinedOutput()
	if err != nil {
		fail(fmt.Errorf("%v\n%s", err, log))
	}
	var work, flags string
	for _, l := range strings.Split(string(log), "\n") {
		if w, ok := strings.CutPrefix(l, "WORK="); ok {
			work = strings.TrimSpace(w)
		}
		if i := strings.Index(l, "program flags "); i >= 0 {
			flags = strings.TrimSpace(l[i:])
		}
	}
	if work == "" {
		fail(fmt.Errorf("no WORK= line in the build output:\n%s", log))
	}
	defer os.RemoveAll(work)
	objs, err := filepath.Glob(filepath.Join(work, "m*.o"))
	check(err)
	sort.Strings(objs)
	var std []string
	for _, o := range objs {
		syms, err := exec.Command(tool("llvm-nm"), "--defined-only", "-j", o).Output()
		check(err)
		if bytes.Contains(append([]byte("\n"), syms...), []byte("\nmain.main\n")) {
			continue // the program's own package
		}
		std = append(std, o)
	}
	check(os.MkdirAll(*out, 0o755))
	ar := filepath.Join(*out, name)
	os.Remove(ar)
	cmd = exec.Command(tool("llvm-ar"), append([]string{"rcs", ar}, std...)...)
	if b, err := cmd.CombinedOutput(); err != nil {
		fail(fmt.Errorf("llvm-ar: %v\n%s", err, b))
	}
	// The archive is published: no directory of this machine in it.
	data, err := os.ReadFile(ar)
	check(err)
	home, _ := os.UserHomeDir()
	wd, _ := os.Getwd()
	for _, p := range []string{home, wd, dir, work, *root} {
		if p != "" && p != "/" && bytes.Contains(data, []byte(p)) {
			os.Remove(ar)
			fail(fmt.Errorf("%s holds %s (build with a marmot whose -trimpath works)", ar, p))
		}
	}
	fmt.Printf("%s: %d objects of %d (the program's own left out); %s\n", ar, len(std), len(objs), flags)
}

// hostPackages: the packages of a program for a web page (deploy/play/bundle.HostPackages).
var hostPackages = []string{
	"github.com/Gaurav-Gosain/marmot/web",
	"github.com/Gaurav-Gosain/marmot/web/wgpu",
	"github.com/Gaurav-Gosain/marmot/web/webgl",
}

func check(err error) {
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "stdobj:", err)
	os.Exit(1)
}
