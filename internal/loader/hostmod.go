package loader

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"
)

// Host packages. A program built for a host (-target web: package web and
// its bindings web/wgpu and web/webgl; -target workers: package workers)
// imports marmot's own packages, github.com/Gaurav-Gosain/marmot/web and
// the others. A program in marmot's module finds them as its own packages.
// A program in another module would need a require of marmot, and the go
// command would then want every module marmot's tools depend on. So when
// Config.HostPackages is set and the main module neither is marmot nor
// requires or replaces it, go list reads another go.mod (-modfile): the
// module's own, plus a require of marmot and a replace that points at a
// module directory of the marmot root's host packages only (symbolic links
// into the root, a go.mod with no requirements). The build needs no network
// and no module cache, and the user's go.mod and go.sum stay as they are.

// MissingHostPackage reports whether err, from a load without HostPackages,
// names a host package (web, its bindings, web/fetch, workers): the build
// can load again with HostPackages. A plain wasip1 program sets it only
// then, so a build that imports no host package loads as before.
func MissingHostPackage(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	for _, p := range hostPackages {
		if !strings.HasPrefix(p, "internal/") && strings.Contains(s, MarmotModule+"/"+p) {
			return true
		}
	}
	return false
}

// MarmotModule is the module path of marmot.
const MarmotModule = "github.com/Gaurav-Gosain/marmot"

// hostPackages are the directories of the root that the host module holds.
var hostPackages = []string{"web", "workers", "internal/hostcall"}

// hostGo is the go version of the host module: its packages need
// generics and range over integers.
const hostGo = "1.22"

// hostModFlag returns the -modfile go.mod for go list of a load, or "" when
// the build needs none (see above). A go.mod that cannot be read or
// written gives "": go list then reports the missing packages itself.
func hostModFlag(cfg Config) string {
	if !cfg.HostPackages {
		return ""
	}
	f, err := hostModFile(cfg)
	if err != nil {
		if cfg.Log != nil {
			cfg.Log("host packages: %v", err)
		}
		return ""
	}
	return f
}

// HostModFlag is the go.mod (or "") that go list of cfg gets as -modfile,
// for other go commands of the build that must resolve the same imports.
func HostModFlag(cfg Config) string {
	return hostModFlag(cfg)
}

func hostModFile(cfg Config) (string, error) {
	dir, err := filepath.Abs(cfg.Dir)
	if err != nil {
		return "", err
	}
	gomod := ""
	for d := dir; ; d = filepath.Dir(d) {
		if os.Getenv("GOWORK") != "off" && fileExists(filepath.Join(d, "go.work")) {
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
	if cfg.ModFlag != "mod" && fileExists(filepath.Join(filepath.Dir(gomod), "vendor", "modules.txt")) {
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
	if mf.Module != nil && mf.Module.Mod.Path == MarmotModule {
		return "", nil
	}
	for _, r := range mf.Require {
		if r.Mod.Path == MarmotModule {
			return "", nil
		}
	}
	for _, r := range mf.Replace {
		if r.Old.Path == MarmotModule {
			return "", nil
		}
	}
	root, err := filepath.Abs(cfg.Root)
	if err != nil {
		return "", err
	}
	base := filepath.Join(filepath.Dir(GoCache(root)), "hostmod")
	mod, err := hostModule(base, root)
	if err != nil {
		return "", err
	}
	if err := mf.AddRequire(MarmotModule, "v0.0.0"); err != nil {
		return "", err
	}
	if err := mf.AddReplace(MarmotModule, "", mod, ""); err != nil {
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
	for _, p := range hostPackages {
		link, target := filepath.Join(d, filepath.FromSlash(p)), filepath.Join(root, filepath.FromSlash(p))
		if t, err := os.Readlink(link); err == nil && t == target {
			continue
		}
		if !fileExists(target) {
			continue // a root without this package: its imports fail as before
		}
		tmp := fmt.Sprintf("%s.%d", link, os.Getpid())
		_ = os.Remove(tmp)
		if err := os.Symlink(target, tmp); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, link); err != nil {
			return "", err
		}
	}
	mod := fmt.Sprintf("// The host packages of the marmot root %s (made by marmot's loader).\nmodule %s\n\ngo %s\n", root, MarmotModule, hostGo)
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
	tmp := fmt.Sprintf("%s.%d", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
