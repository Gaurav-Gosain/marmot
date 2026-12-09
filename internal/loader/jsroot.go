package loader

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The js target (GOOS=js GOARCH=wasm, -target js/wasm) splits the program in
// two. Packages outside GOROOT build as GOOS=js: their build constraints,
// file name suffixes and runtime.GOOS all say js. Packages of GOROOT/src keep
// marmot's wasip1 system layer, whose WASI calls the page's host serves:
// they build exactly as for GOOS=wasip1. Std's own js files (syscall/js over
// a fake Node fs) are not used.
//
// go list runs once, with GOOS=js, so the merged GOROOT of the js target
// (_goroot-js-KEY) presents each std package with the files that GOOS=wasip1
// selects, written so that GOOS=js selects them:
//
//   - a file named for js (x_js.go, x_js_wasm.go) is left out;
//   - a file named for wasip1 gets _js after the GOOS element
//     (x_wasip1.go is x_wasip1_js.go, x_wasip1_wasm.go is x_wasip1_js_wasm.go);
//   - its //go:build and // +build lines swap the terms js and wasip1, so a
//     line is true under js exactly when it was true under wasip1;
//   - comparisons of GOOS with "js" or "wasip1" on one line swap the two
//     strings, so std code that tests runtime.GOOS takes its wasip1 branch.
//
// Changed files are copies; every other file stays a symlink. Two packages
// keep their files as they are: internal/goos, so that runtime.GOOS and
// internal/goos.GOOS are "js" in every package, and syscall/js, the package
// whose job is the js target. GOROOT/src/cmd and testdata directories are
// not programs' packages and stay links.

// jsRuleVersion changes when the rule above changes, so that old js GOROOTs
// are not reused.
const jsRuleVersion = "js1"

// jsKeepAsIs reports whether the std package at rel (relative to src) keeps
// its files unchanged under the js target.
func jsKeepAsIs(rel string) bool {
	rel = filepath.ToSlash(rel)
	return rel == "internal/goos" || rel == "syscall/js"
}

// jsLinkDir reports whether the directory rel (relative to src) stays one
// symlink under the js target.
func jsLinkDir(rel string) bool {
	rel = filepath.ToSlash(rel)
	return rel == "cmd" || filepath.Base(rel) == "testdata" || jsKeepAsIs(rel)
}

// jsFileName returns the name of a std file under the js target, and false
// for a file the target leaves out. Names follow go/build's GOOS and GOARCH
// suffix rule.
func jsFileName(name string) (string, bool) {
	if !strings.HasSuffix(name, ".go") {
		return name, true
	}
	stem := strings.TrimSuffix(name, ".go")
	test := strings.HasSuffix(stem, "_test")
	stem = strings.TrimSuffix(stem, "_test")
	i := strings.Index(stem, "_")
	if i < 0 {
		return name, true
	}
	l := strings.Split(stem[i:], "_")
	n := len(l)
	osAt := -1
	if n >= 2 && knownOS[l[n-2]] && knownArch[l[n-1]] {
		osAt = n - 2
	} else if n >= 1 && knownOS[l[n-1]] {
		osAt = n - 1
	}
	if osAt < 0 {
		return name, true
	}
	switch l[osAt] {
	case "js":
		return "", false
	case "wasip1":
		l = append(l[:osAt+1], append([]string{"js"}, l[osAt+1:]...)...)
		out := stem[:i] + strings.Join(l, "_")
		if test {
			out += "_test"
		}
		return out + ".go", true
	}
	return name, true
}

var (
	jsTerm     = regexp.MustCompile(`\b(js|wasip1)\b`)
	jsGOOSComp = regexp.MustCompile(`\bGOOS\s*(==|!=)\s*"(js|wasip1)"`)
	jsGOOSLit  = regexp.MustCompile(`"(js|wasip1)"`)
)

func jsSwap(s string) string {
	if s == "js" {
		return "wasip1"
	}
	return "js"
}

// jsSource returns src as the js target sees a std file, and whether it
// differs. Line numbers stay the same.
func jsSource(src []byte) ([]byte, bool) {
	lines := bytes.Split(src, []byte("\n"))
	changed := false
	header := true
	for i, line := range lines {
		t := bytes.TrimSpace(line)
		if header && bytes.HasPrefix(t, []byte("package ")) {
			header = false
		}
		var out []byte
		switch {
		case header && (bytes.HasPrefix(t, []byte("//go:build")) || bytes.HasPrefix(t, []byte("// +build"))):
			out = jsTerm.ReplaceAllFunc(line, func(m []byte) []byte { return []byte(jsSwap(string(m))) })
		case !header && bytes.Contains(line, []byte("GOOS")):
			out = jsGOOSComp.ReplaceAllFunc(line, func(m []byte) []byte {
				return jsGOOSLit.ReplaceAllFunc(m, func(q []byte) []byte { return []byte(`"` + jsSwap(string(q[1:len(q)-1])) + `"`) })
			})
		default:
			continue
		}
		if !bytes.Equal(out, line) {
			lines[i] = out
			changed = true
		}
	}
	if !changed {
		return src, false
	}
	return bytes.Join(lines, []byte("\n")), true
}

// jsLibSrcKey hashes the lib/src files that the js rule rewrites: their
// copies in the js GOROOT do not follow later edits, so an edit must give a
// new GOROOT. Files the rule leaves alone are links and need no key.
func jsLibSrcKey(libSrc string) (string, error) {
	h := sha256.New()
	fmt.Fprintln(h, jsRuleVersion)
	var paths []string
	err := filepath.WalkDir(libSrc, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		rel, _ := filepath.Rel(libSrc, p)
		if d.IsDir() {
			if rel != "." && jsLinkDir(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, ".go") {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		if out, ok := jsSource(data); ok {
			s := sha256.Sum256(out)
			fmt.Fprintf(h, "%s %x\n", p, s[:])
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// jsStockDir places the stock directory stock (rel relative to src, not in
// lib/src) at dst under the js target. A directory in which the rule changes
// nothing, below it included, stays one symlink: //go:embed rejects files
// that are symlinks, and links are cheaper.
func jsStockDir(dst, stock, rel string) (changed bool, err error) {
	ents, err := os.ReadDir(stock)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return false, err
	}
	for _, e := range ents {
		name := e.Name()
		src := filepath.Join(stock, name)
		isDir := e.IsDir()
		if !isDir && e.Type()&fs.ModeSymlink != 0 {
			if fi, err := os.Stat(src); err == nil {
				isDir = fi.IsDir()
			}
		}
		switch {
		case isDir && !jsLinkDir(filepath.Join(rel, name)):
			c, err := jsStockDir(filepath.Join(dst, name), src, filepath.Join(rel, name))
			if err != nil {
				return false, err
			}
			changed = changed || c
		case isDir:
			if err := os.Symlink(src, filepath.Join(dst, name)); err != nil {
				return false, err
			}
		default:
			c, err := jsPlace(src, dst, name)
			if err != nil {
				return false, err
			}
			changed = changed || c
		}
	}
	if changed {
		return true, nil
	}
	if err := os.RemoveAll(dst); err != nil {
		return false, err
	}
	return false, os.Symlink(stock, dst)
}

// jsLink places the std file src at dir/name under the js target: left out,
// a symlink, or a rewritten copy.
func jsLink(src, dir, name string) error {
	_, err := jsPlace(src, dir, name)
	return err
}

// jsPlace is jsLink, and reports whether the file is left out or rewritten.
func jsPlace(src, dir, name string) (bool, error) {
	newName, keep := jsFileName(name)
	if !keep {
		return true, nil
	}
	if !strings.HasSuffix(name, ".go") {
		return false, os.Symlink(src, filepath.Join(dir, name))
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return false, err
	}
	out, changed := jsSource(data)
	if !changed && newName == name {
		return false, os.Symlink(src, filepath.Join(dir, name))
	}
	return true, os.WriteFile(filepath.Join(dir, newName), out, 0o644)
}

// knownOS and knownArch are go/build's lists (internal/syslist) of GOOS and
// GOARCH values that file name suffixes may name.
var knownOS = map[string]bool{
	"aix": true, "android": true, "darwin": true, "dragonfly": true, "freebsd": true,
	"hurd": true, "illumos": true, "ios": true, "js": true, "linux": true, "nacl": true,
	"netbsd": true, "openbsd": true, "plan9": true, "solaris": true, "wasip1": true,
	"windows": true, "zos": true,
}

var knownArch = map[string]bool{
	"386": true, "amd64": true, "amd64p32": true, "arm": true, "armbe": true, "arm64": true,
	"arm64be": true, "loong64": true, "mips": true, "mipsle": true, "mips64": true,
	"mips64le": true, "mips64p32": true, "mips64p32le": true, "ppc": true, "ppc64": true,
	"ppc64le": true, "riscv": true, "riscv64": true, "s390": true, "s390x": true,
	"sparc": true, "sparc64": true, "wasm": true,
}
