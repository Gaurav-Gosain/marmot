// Command pack makes a dependency pack of the browser playground: what the page's compiler
// needs to build a program that imports modules, as one tar that the page loads over its
// file system (play-fs.tar, deploy/play/bundle) on the first edit of such a program:
//
//	/root/packs/PATH@VERSION   the Go files of each package of the modules the program uses,
//	                           with the module's go.mod (play.frontGoMod replaces each module
//	                           the program's go.mod requires with its directory here)
//	/goroot/src/...            the standard packages the program needs that the bundle lacks
//	/root/build/cache/...      their export data and the modules', made by marmot-play.wasm
//
// Only files the bundle does not have go in. The object files come from deploy/play/stdobj
// -pack (the standard library and these packages built together, per mode).
//
//	go run ./deploy/play/pack -wasm marmot-play.wasm -bundle play-fs.tar \
//		-src prog.go -mod prog.mod -sum prog.sum -o pack.tar
//
// Needs node (to run marmot-play.wasm), the go command, and the modules in the module cache
// (GOFLAGS=-mod=mod, GOPROXY as set: off reads only the cache).
package main

import (
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/marmot/deploy/play/playfs"
	"github.com/Gaurav-Gosain/marmot/internal/loader"
)

func main() {
	wasm := flag.String("wasm", "", "marmot-play.wasm")
	bundle := flag.String("bundle", "", "play-fs.tar of the same marmot-play.wasm (deploy/play/bundle)")
	src := flag.String("src", "", "the program (one .go file)")
	mod := flag.String("mod", "", "its go.mod")
	sum := flag.String("sum", "", "its go.sum")
	out := flag.String("o", "pack.tar", "output tar")
	root := flag.String("root", ".", "marmot repository (lib/src)")
	flag.Parse()
	if *wasm == "" || *bundle == "" || *src == "" || *mod == "" {
		fail(fmt.Errorf("-wasm, -bundle, -src and -mod are required"))
	}
	stage, err := os.MkdirTemp("", "play-pack-")
	check(err)
	defer os.RemoveAll(stage)
	abs, err := filepath.Abs(*root)
	check(err)
	dst := filepath.Join(stage, "fs")
	had, err := playfs.ReadTar(*bundle, dst)
	check(err)
	before := map[string]time.Time{}
	check(filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		check(err)
		if !d.IsDir() {
			info, err := d.Info()
			check(err)
			before[rel(dst, p)] = info.ModTime()
		}
		return nil
	}))
	merged, err := loader.MergedGOROOT(goEnv("GOROOT"), filepath.Join(abs, "lib", "src"), filepath.Join(stage, "merge"))
	check(err)

	// The program's packages, as go list has them for wasip1/wasm.
	prog := filepath.Join(stage, "prog")
	check(os.MkdirAll(prog, 0o755))
	check(os.WriteFile(filepath.Join(prog, "main.go"), mustRead(*src), 0o644))
	check(os.WriteFile(filepath.Join(prog, "go.mod"), mustRead(*mod), 0o644))
	if *sum != "" {
		check(os.WriteFile(filepath.Join(prog, "go.sum"), mustRead(*sum), 0o644))
	}
	// A program that imports a host package (web/fetch) gets marmot's host module, as the
	// build of the page's archives does (loader.Config.HostPackages).
	listArgs := []string{"list", "-deps"}
	if importsHost(*src) {
		if m := loader.HostModFlag(loader.Config{Dir: prog, Root: abs, HostPackages: true}); m != "" {
			listArgs = append(listArgs, "-modfile="+m)
		}
	}
	cmd := exec.Command("go", append(listArgs, "-f",
		"{{.ImportPath}}\t{{.Dir}}\t{{.Standard}}\t{{with .Module}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}", ".")...)
	cmd.Env = append(os.Environ(), "GOROOT="+merged, "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0",
		"GOFLAGS=-tags=marmot,purego,noasm,math_big_pure_go -mod=mod", "GOTOOLCHAIN=local", "GOWORK=off")
	cmd.Dir = prog
	cmd.Stderr = os.Stderr
	listed, err := cmd.Output()
	check(err)
	var nstd, nmod, nhost int
	var srcBytes int64
	mods := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(listed)), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 3 || f[0] == "unsafe" {
			continue
		}
		path, dir, std := f[0], f[1], f[2] == "true"
		switch {
		case std:
			to := filepath.Join(dst, "goroot", "src", filepath.FromSlash(path))
			// in the bundle: its Go files are (a directory alone is the parent of another
			// package, as image is of image/color)
			if hasGoFiles(to) {
				continue
			}
			n, err := playfs.CopyGoFiles(dir, to)
			check(err)
			srcBytes += n
			nstd++
		case len(f) >= 4 && f[3] == loader.MarmotModule:
			// a host package: under /root, where the page's go.mod replaces marmot
			// (play.frontGoMod); the bundle has package web and its bindings
			to := filepath.Join(dst, "root", filepath.FromSlash(strings.TrimPrefix(path, loader.MarmotModule+"/")))
			if hasGoFiles(to) {
				continue
			}
			n, err := playfs.CopyGoFiles(dir, to)
			check(err)
			srcBytes += n
			nhost++
		case len(f) == 6 && f[3] != "" && f[3] != "play":
			mpath, mver, mdir := f[3], f[4], f[5]
			base := filepath.Join(dst, "root", "packs", filepath.FromSlash(mpath)+"@"+mver)
			r, err := filepath.Rel(mdir, dir)
			check(err)
			n, err := playfs.CopyGoFiles(dir, filepath.Join(base, r))
			check(err)
			srcBytes += n
			nmod++
			if !mods[base] {
				mods[base] = true
				gm := []byte("module " + mpath + "\n")
				if b, err := os.ReadFile(filepath.Join(mdir, "go.mod")); err == nil {
					gm = b
				}
				check(os.WriteFile(filepath.Join(base, "go.mod"), gm, 0o644))
				check(os.Chtimes(filepath.Join(base, "go.mod"), playfs.FixedTime, playfs.FixedTime))
			}
		}
	}
	fmt.Printf("pack: %d module packages from %d modules, %d host packages, %d more standard packages, %.1f MB of Go source\n",
		nmod, len(mods), nhost, nstd, float64(srcBytes)/(1<<20))

	// Export data: marmot-play.wasm compiles the program as the page does.
	for _, d := range []string{"tmp", "play"} {
		check(os.MkdirAll(filepath.Join(dst, d), 0o755))
	}
	check(os.WriteFile(filepath.Join(dst, "play", "main.go"), mustRead(*src), 0o644))
	check(os.WriteFile(filepath.Join(dst, "play", "go.mod"), mustRead(*mod), 0o644))
	run := exec.Command("node", "--no-warnings", filepath.Join(abs, "tests", "wasm", "run.mjs"), "--dir", dst+":/",
		*wasm, "-mode", "dev", "-mod", "/play/go.mod", "-stages", "ssa,mlir", "/play/main.go")
	run.Env = []string{"HOME=/tmp", "PWD=/play", "TMPDIR=/tmp", "MARMOT_ROOT=/root", "MARMOT_MERGED_GOROOT=/goroot", "PATH=" + os.Getenv("PATH")}
	// the reply (with the stages) to a file: node writes a large reply to a pipe with
	// non-blocking writes, which fail with EAGAIN when the pipe is full
	outf, err := os.CreateTemp(stage, "reply")
	check(err)
	run.Stdout, run.Stderr = outf, outf
	t0 := time.Now()
	err = run.Run()
	check(outf.Close())
	res := mustRead(outf.Name())
	if err != nil || !strings.Contains(string(res), `"ok":true`) {
		fail(fmt.Errorf("compiling the program with marmot-play.wasm: %v\n%s", err, lastLines(string(res), 30)))
	}
	fmt.Printf("export data made by marmot-play.wasm in %.1f s\n", time.Since(t0).Seconds())
	check(os.RemoveAll(filepath.Join(dst, "tmp")))
	check(os.RemoveAll(filepath.Join(dst, "play")))

	// The tar: the files the bundle does not have, or has other ones of.
	var n int
	check(playfs.WriteTar(dst, *out, func(r string, info fs.FileInfo) bool {
		t, ok := before[r]
		size, inTar := had[r]
		keep := !ok || !inTar || size != info.Size() || !t.Equal(info.ModTime())
		if keep {
			n++
		}
		return keep
	}))
	st, err := os.Stat(*out)
	check(err)
	fmt.Printf("%s: %d files, %.1f MB\n", *out, n, float64(st.Size())/(1<<20))
}

// importsHost: the program at p imports one of marmot's packages (a host package).
func importsHost(p string) bool {
	f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
	check(err)
	for _, im := range f.Imports {
		if path, _ := strconv.Unquote(im.Path.Value); strings.HasPrefix(path, loader.MarmotModule+"/") {
			return true
		}
	}
	return false
}

// hasGoFiles: dir holds a .go file.
func hasGoFiles(dir string) bool {
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
			return true
		}
	}
	return false
}

func rel(dir, p string) string {
	return filepath.ToSlash(strings.TrimPrefix(p, dir+string(filepath.Separator)))
}

func goEnv(k string) string {
	out, err := exec.Command("go", "env", k).Output()
	check(err)
	return strings.TrimSpace(string(out))
}

func mustRead(p string) []byte {
	b, err := os.ReadFile(p)
	check(err)
	return b
}

func lastLines(s string, n int) string {
	ls := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, "\n")
}

func check(err error) {
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "pack:", err)
	os.Exit(1)
}
