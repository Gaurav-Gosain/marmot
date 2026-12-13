package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// The go command refuses overlays beneath GOMODCACHE. These tests build
// with marmot where a module-cache path meets an overlay: -coverpkg on a
// module-cache dependency (the cover overlay replaces its files), and a
// GOROOT that is a toolchain download beneath GOMODCACHE.

// modCacheMarmot returns build/bin/marmot, or skips the test.
func modCacheMarmot(t *testing.T) (marmot, root string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	marmot = filepath.Join(root, "build", "bin", "marmot")
	if _, err := os.Stat(marmot); err != nil {
		t.Skip("no build/bin/marmot")
	}
	return marmot, root
}

// TestCoverModCacheDep builds a program with -coverpkg naming a dependency
// in the module cache, runs it and checks that the profile counts the
// dependency's blocks. Once -coverpkg names the main package too, once it
// does not: then main gets only the init hook that writes the profile, as
// cmd/go's regonly mode does (the profile was empty).
func TestCoverModCacheDep(t *testing.T) {
	marmot, root := modCacheMarmot(t)
	out, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		t.Skip(err)
	}
	const mod, ver = "github.com/rivo/uniseg", "v0.4.7"
	if _, err := os.Stat(filepath.Join(strings.TrimSpace(string(out)), mod+"@"+ver)); err != nil {
		t.Skip(mod + " " + ver + " is not in the module cache")
	}
	sums, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	var sum strings.Builder
	for line := range strings.Lines(string(sums)) {
		if strings.HasPrefix(line, mod+" "+ver) {
			sum.WriteString(line)
		}
	}
	src, dir := t.TempDir(), t.TempDir()
	for name, text := range map[string]string{
		"go.mod":  "module example.com/covdep\n\ngo 1.25.0\n\nrequire " + mod + " " + ver + "\n",
		"go.sum":  sum.String(),
		"main.go": "package main\n\nimport \"" + mod + "\"\n\nfunc main() { println(uniseg.StringWidth(\"abc\")) }\n",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i, pkgs := range []string{mod + ",example.com/covdep", mod} {
		coverModCacheRun(t, marmot, src, filepath.Join(dir, strconv.Itoa(i)), mod, pkgs)
	}
}

// coverModCacheRun builds src with -coverpkg pkgs in dir, runs it and
// checks the profile for mod's width.go.
func coverModCacheRun(t *testing.T, marmot, src, dir, mod, pkgs string) {
	t.Helper()
	exe, cov := filepath.Join(dir, "p"), filepath.Join(dir, "cov")
	if err := os.MkdirAll(cov, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(marmot, "build", "-coverpkg", pkgs, "-o", exe, ".")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "MARMOT_TIER1=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("marmot build -coverpkg %s: %v\n%s", pkgs, err, out)
	}
	run := exec.Command(exe)
	run.Env = append(os.Environ(), "GOCOVERDIR="+cov)
	if out, err := run.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "3" {
		t.Fatalf("program: %v, output %q, want 3", err, out)
	}
	txt := filepath.Join(dir, "cov.txt")
	if out, err := exec.Command("go", "tool", "covdata", "textfmt", "-i="+cov, "-o="+txt).CombinedOutput(); err != nil {
		t.Fatalf("covdata: %v\n%s", err, out)
	}
	data, err := os.ReadFile(txt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), mod+"/width.go:") {
		t.Errorf("-coverpkg %s: the profile has no blocks of %s/width.go:\n%s", pkgs, mod, data)
	}
}

// TestGOROOTInModCache builds a program that imports encoding/json with
// GOROOT beneath GOMODCACHE, where go puts a toolchain it downloads
// (GOTOOLCHAIN=auto): GOMODCACHE/golang.org/toolchain@VERSION.
func TestGOROOTInModCache(t *testing.T) {
	marmot, _ := modCacheMarmot(t)
	out, err := exec.Command("go", "env", "GOROOT", "GOVERSION").Output()
	if err != nil {
		t.Skip(err)
	}
	f := strings.Fields(string(out))
	if len(f) < 2 {
		t.Skipf("go env: %q", out)
	}
	realRoot := f[0]
	modCache := t.TempDir()
	goroot := filepath.Join(modCache, "golang.org", "toolchain@v0.0.1-"+f[1]+"."+runtime.GOOS+"-"+runtime.GOARCH)
	if err := os.MkdirAll(filepath.Dir(goroot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realRoot, goroot); err != nil {
		t.Fatal(err)
	}
	src, exe := t.TempDir(), filepath.Join(t.TempDir(), "p")
	for name, text := range map[string]string{
		"go.mod":  "module example.com/jsonroot\n\ngo 1.25.0\n",
		"main.go": "package main\n\nimport (\n\t\"encoding/json\"\n\t\"os\"\n)\n\nfunc main() {\n\tb, _ := json.Marshal(map[string]int{\"a\": 1})\n\tos.Stdout.Write(b)\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(marmot, "build", "-o", exe, ".")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "GOROOT="+goroot, "GOMODCACHE="+modCache, "GOTOOLCHAIN=local", "GOFLAGS=", "MARMOT_TIER1=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("marmot build with GOROOT %s: %v\n%s", goroot, err, out)
	}
	if out, err := exec.Command(exe).CombinedOutput(); err != nil || string(out) != `{"a":1}` {
		t.Fatalf("program: %v, output %q", err, out)
	}
}
