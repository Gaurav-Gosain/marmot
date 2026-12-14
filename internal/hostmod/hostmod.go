// Package hostmod gives a module that does not require marmot the host
// packages of a marmot root: package web and its bindings (web/wgpu,
// web/webgl, web/fetch), package workers and its D1 driver (workers/d1),
// packages vec, linalg and cpu, package mgo, the support package of .mgo
// lowerings, and package gpu (Packages). A program in marmot's module finds
// them as its own packages. A program in another module would need a
// require of marmot, and the go command would then want every module
// marmot's tools depend on. So the go command reads another go.mod
// (-modfile): the module's own, plus a require of marmot and a replace that
// points at a module directory of the root's host packages only (symbolic
// links into the root, a go.mod with no requirements). It needs no network
// and no module cache, and the user's go.mod and go.sum stay as they are.
//
// The loader uses it for builds (loader.Config.HostPackages); marmot check
// and the language server use Retry: a go list that names a missing host
// package runs again with the -modfile.
package hostmod

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"golang.org/x/mod/modfile"
)

// Module is the module path of marmot.
const Module = "github.com/Gaurav-Gosain/marmot"

// Packages are the host packages: the root's library packages, by their path in
// the root, that a program outside marmot's module may import (and
// internal/hostcall, which they use). Other lists of host packages derive from
// this one (deploy/play/playfs.HostPackages); TestPackages checks it against the
// root's directories.
var Packages = []string{"web", "web/fetch", "web/webgl", "web/wgpu", "workers", "workers/d1", "workers/internal/rowscan", "vec", "linalg", "cpu", "mgo", "gpu", "internal/hostcall"}

// dirs are the directories of the root that the host module holds: the
// packages of Packages that are not inside another one.
var dirs = func() []string {
	var ds []string
	for _, p := range Packages {
		inside := false
		for _, q := range Packages {
			inside = inside || strings.HasPrefix(p, q+"/")
		}
		if !inside {
			ds = append(ds, p)
		}
	}
	return ds
}()

// hostGo is the go version of the host module: its packages need
// generics and range over integers.
const hostGo = "1.22"

// Missing reports whether text (an error, or go list output) names a host
// package (Packages, internal ones aside): the go command can run
// again with the host module (ModFile).
func Missing(text string) bool {
	for _, p := range dirs {
		if !strings.HasPrefix(p, "internal/") && strings.Contains(text, Module+"/"+p) {
			return true
		}
	}
	return false
}

// GoCache is the Go build cache of the go commands marmot runs for root
// (MARMOT_GOCACHE, or build/cache/gocache of the root). The host module
// files go beside it.
func GoCache(root string) string {
	return goCache(root, nil)
}

func goCache(root string, env []string) string {
	if d := getenv(env, "MARMOT_GOCACHE"); d != "" {
		return d
	}
	return filepath.Join(root, "build", "cache", "gocache")
}

// getenv is the value of key in env (the last one, as exec takes it), or in the
// process's environment when env has none: env is what a caller adds to the go command's
// environment, or that whole environment.
func getenv(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], key+"="); ok {
			return v
		}
	}
	return os.Getenv(key)
}

// Retry is the -modfile argument for a go list in dir whose output or error
// (text) names a missing host package, or "" when the go command should not
// run again: text names none, GOFLAGS (env, or the process's when env has
// none) already sets -modfile, no marmot root is known (root ""), or ModFile
// gives none (a workspace, a vendored module, a module that requires marmot).
func Retry(dir, root string, env []string, text string) string {
	if root == "" || !Missing(text) {
		return ""
	}
	if strings.Contains(getenv(env, "GOFLAGS"), "-modfile") {
		return ""
	}
	f, err := modFile(dir, root, "", env)
	if err != nil || f == "" {
		return ""
	}
	return "-modfile=" + f
}

// ModFile returns the go.mod with the host module for go commands in dir, or
// "" when they need none: a workspace, no module, a vendored module (unless
// modFlag is "mod"), or a module that is marmot or requires or replaces it.
// The file depends only on the module's go.mod and go.sum and the root, so
// the go list cache still hits.
func ModFile(dir, root, modFlag string) (string, error) {
	return modFile(dir, root, modFlag, nil)
}

// modFile is ModFile with GOWORK and MARMOT_GOCACHE read from env (getenv).
func modFile(dir, root, modFlag string, env []string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	gomod := ""
	for d := dir; ; d = filepath.Dir(d) {
		if getenv(env, "GOWORK") != "off" && fileExists(filepath.Join(d, "go.work")) {
			return "", nil // a workspace: the user lists marmot there
		}
		if gomod == "" && fileExists(filepath.Join(d, "go.mod")) {
			gomod = filepath.Join(d, "go.mod")
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	if gomod == "" {
		return "", nil // no module: GOPATH mode or a file list outside one
	}
	// A vendored module builds from vendor/modules.txt, which lists no marmot: a require of
	// it would make go list fail with inconsistent vendoring.
	if modFlag != "mod" && fileExists(filepath.Join(filepath.Dir(gomod), "vendor", "modules.txt")) {
		return "", nil
	}
	data, err := os.ReadFile(gomod)
	if err != nil {
		return "", err
	}
	mf, err := modfile.Parse(gomod, data, nil)
	if err != nil {
		return "", nil // go list reports it
	}
	if mf.Module != nil && mf.Module.Mod.Path == Module {
		return "", nil
	}
	for _, r := range mf.Require {
		if r.Mod.Path == Module {
			return "", nil
		}
	}
	for _, r := range mf.Replace {
		if r.Old.Path == Module {
			return "", nil
		}
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return "", err
	}
	base := filepath.Join(filepath.Dir(goCache(root, env)), "hostmod")
	mod, err := hostModule(base, root)
	if err != nil {
		return "", err
	}
	if err := mf.AddRequire(Module, "v0.0.0"); err != nil {
		return "", err
	}
	if err := mf.AddReplace(Module, "", mod, ""); err != nil {
		return "", err
	}
	out, err := mf.Format()
	if err != nil {
		return "", err
	}
	sum, err := os.ReadFile(filepath.Join(filepath.Dir(gomod), "go.sum"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	// One file per go.mod and go.sum content: the same module gets the same
	// path in GOFLAGS each build, so the go list cache still hits.
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%d\n%s\n%d\n%s", mod, len(out), out, len(sum), sum)
	d := filepath.Join(base, "main-"+hex.EncodeToString(h.Sum(nil))[:16])
	if err := os.MkdirAll(d, 0o755); err != nil {
		return "", err
	}
	if err := writeIfChanged(filepath.Join(d, "go.sum"), sum); err != nil {
		return "", err
	}
	path := filepath.Join(d, "go.mod")
	if err := writeIfChanged(path, out); err != nil {
		return "", err
	}
	return path, nil
}

// hostModule makes (once) the module directory of the root's host
// packages under base and returns it.
func hostModule(base, root string) (string, error) {
	h := sha256.Sum256([]byte(root))
	d := filepath.Join(base, "marmot-"+hex.EncodeToString(h[:])[:16])
	if err := os.MkdirAll(filepath.Join(d, "internal"), 0o755); err != nil {
		return "", err
	}
	for _, p := range dirs {
		link, target := filepath.Join(d, filepath.FromSlash(p)), filepath.Join(root, filepath.FromSlash(p))
		if t, err := os.Readlink(link); err == nil && t == target {
			continue
		}
		if !fileExists(target) {
			continue // a root without this package: its imports fail as before
		}
		tmp := tmpName(link)
		if err := os.Symlink(target, tmp); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, link); err != nil {
			_ = os.Remove(tmp)
			return "", err
		}
	}
	mod := fmt.Sprintf("// The host packages of the marmot root %s (made by marmot's loader).\nmodule %s\n\ngo %s\n", root, Module, hostGo)
	if err := writeIfChanged(filepath.Join(d, "go.mod"), []byte(mod)); err != nil {
		return "", err
	}
	return d, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// writeIfChanged writes data to path through a temporary file and a rename,
// unless the file already holds data.
func writeIfChanged(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// tmpSeq makes temporary names unique within the process: one process (the language
// server's daemon) can make the same host module for several clients at once.
var tmpSeq atomic.Int64

// tmpName is a name beside path that no other writer uses: the process and a sequence.
func tmpName(path string) string {
	return fmt.Sprintf("%s.%d.%d", path, os.Getpid(), tmpSeq.Add(1))
}
