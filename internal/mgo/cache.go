package mgo

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// CachedArity wraps an Arity with a cache in dir, one entry per package
// (the directory of a site). A package's key holds everything its result
// counts can depend on: salt (the tool and the environment), the sites of
// the package, the .go and .mgo files of the package and of every package
// of the module that it imports, directly or not, and go.mod, go.sum and
// go.work of the module that holds root (the signatures of other modules
// are fixed by go.sum; a go.mod that replaces a module with a directory
// turns the cache off). An edit to a package therefore runs the type pass
// again only for the packages that import it. A module inside a go.work
// workspace falls back to one key over the whole module, because the
// workspace can replace any import. Packages whose key misses go to arity
// together; their answers are stored per package.
func CachedArity(dir, root, salt string, files []File, arity Arity) Arity {
	return func(sites []Site) (map[Site]Result, error) {
		kc := newKeyer(root, salt, files)
		byDir := map[string][]Site{}
		var dirs []string
		for _, s := range sites {
			d := filepath.Dir(s.File)
			if byDir[d] == nil {
				dirs = append(dirs, d)
			}
			byDir[d] = append(byDir[d], s)
		}
		sort.Strings(dirs)
		res := map[Site]Result{}
		var miss []Site
		paths := map[string]string{}
		for _, d := range dirs {
			ss := byDir[d]
			key, err := kc.key(d, ss)
			if err != nil {
				miss = append(miss, ss...)
				continue
			}
			path := filepath.Join(dir, key[:2], key+".json")
			paths[d] = path
			if stored, ok := readStored(path, len(ss)); ok {
				for i, s := range ss {
					if stored[i].Known {
						res[s] = stored[i].Result
					}
				}
				continue
			}
			miss = append(miss, ss...)
		}
		if len(miss) == 0 {
			return res, nil
		}
		got, err := arity(miss)
		if err != nil {
			return nil, err
		}
		maps.Copy(res, got)
		for _, d := range dirs {
			path, ok := paths[d]
			if !ok {
				continue
			}
			if _, hit := readStored(path, len(byDir[d])); hit {
				continue
			}
			ss := byDir[d]
			stored := make([]storedResult, len(ss))
			for i, s := range ss {
				stored[i].Result, stored[i].Known = got[s]
			}
			writeStored(path, stored)
		}
		return res, nil
	}
}

type storedResult struct {
	Result
	Known bool
}

func readStored(path string, n int) ([]storedResult, bool) {
	data, ok := rootdir.ReadEntry(path) // a cut, flipped or old entry (no trailer) is a miss
	if !ok {
		return nil, false
	}
	var stored []storedResult
	if json.Unmarshal(data, &stored) != nil || len(stored) != n {
		return nil, false
	}
	return stored, true
}

// writeStored is best effort: a failed write only costs the next build a
// type pass.
func writeStored(path string, stored []storedResult) {
	data, err := json.Marshal(stored)
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
	_ = rootdir.WriteEntry(path, data)
}

// keyer computes package keys. It reads each package directory once.
type keyer struct {
	root, salt, modPath string
	mgo                 map[string][]File // .mgo files by directory
	pkgs                map[string]*pkgInfo
	module              []byte // go.mod, go.sum and go.work, hashed
	workspace           bool
	err                 error
}

type pkgInfo struct {
	files   []string // .go and .mgo files, sorted, outputs excluded
	imports []string // directories of the module's packages it imports
	err     error
}

func newKeyer(root, salt string, files []File) *keyer {
	k := &keyer{root: root, salt: salt, mgo: map[string][]File{}, pkgs: map[string]*pkgInfo{}}
	for _, f := range files {
		d := filepath.Dir(f.Name)
		k.mgo[d] = append(k.mgo[d], f)
	}
	var b bytes.Buffer
	for _, n := range []string{"go.mod", "go.sum", "go.work", "vendor/modules.txt"} {
		data, err := os.ReadFile(filepath.Join(root, n))
		if err != nil {
			if !os.IsNotExist(err) {
				k.err = err
			}
			continue
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(&b, "%s %x\n", n, sum)
		if n == "go.mod" {
			k.modPath = modulePath(data)
			if localReplace(data) {
				// The files of a replacement on disk are not in any key.
				k.err = fmt.Errorf("go.mod replaces a module with a directory")
			}
		}
	}
	k.module = b.Bytes()
	// A go.work above the module can also replace its imports.
	for d := root; ; {
		if _, err := os.Stat(filepath.Join(d, "go.work")); err == nil {
			k.workspace = true
			break
		}
		p := filepath.Dir(d)
		if p == d {
			break
		}
		d = p
	}
	if k.modPath == "" && k.err == nil {
		k.err = fmt.Errorf("no module path in %s", filepath.Join(root, "go.mod"))
	}
	return k
}

func modulePath(gomod []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(gomod))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && f[0] == "module" {
			p, err := strconv.Unquote(f[1])
			if err != nil {
				p = f[1]
			}
			return p
		}
	}
	return ""
}

// localReplace reports whether go.mod replaces a module with a directory.
func localReplace(gomod []byte) bool {
	for l := range strings.SplitSeq(string(gomod), "\n") {
		_, to, ok := strings.Cut(l, "=>")
		if !ok {
			continue
		}
		t := strings.TrimSpace(to)
		if strings.HasPrefix(t, ".") || strings.HasPrefix(t, "/") || filepath.IsAbs(t) {
			return true
		}
	}
	return false
}

// key returns the cache key of the package in dir for its sites.
func (k *keyer) key(dir string, sites []Site) (string, error) {
	if k.err != nil {
		return "", k.err
	}
	h := sha256.New()
	fmt.Fprintf(h, "mgo arity 4\n%s\n%s", k.salt, k.module)
	for _, s := range sites {
		fmt.Fprintf(h, "site %s %d %d %q\n", s.File, s.Line, s.Col, s.Call)
	}
	var dirs []string
	if k.workspace {
		dirs = k.allDirs()
	} else {
		seen := map[string]bool{}
		var walk func(d string) error
		walk = func(d string) error {
			if seen[d] {
				return nil
			}
			seen[d] = true
			p := k.pkg(d)
			if p.err != nil {
				return p.err
			}
			for _, i := range p.imports {
				if err := walk(i); err != nil {
					return err
				}
			}
			return nil
		}
		if err := walk(dir); err != nil {
			return "", err
		}
		for d := range seen {
			dirs = append(dirs, d)
		}
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		p := k.pkg(d)
		if p.err != nil {
			return "", p.err
		}
		for _, n := range p.files {
			src, err := k.read(n)
			if err != nil {
				return "", err
			}
			sum := sha256.Sum256(src)
			fmt.Fprintf(h, "file %s %x\n", n, sum)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// read returns a .mgo file from the build's set (it may differ from the
// disk only in a test) or a .go file from disk.
func (k *keyer) read(name string) ([]byte, error) {
	for _, f := range k.mgo[filepath.Dir(name)] {
		if f.Name == name {
			return f.Src, nil
		}
	}
	return os.ReadFile(name)
}

// pkg reads the files and module imports of the package in dir.
func (k *keyer) pkg(dir string) *pkgInfo {
	if p, ok := k.pkgs[dir]; ok {
		return p
	}
	p := &pkgInfo{}
	k.pkgs[dir] = p
	ents, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		p.err = err
		return p
	}
	seen := map[string]bool{}
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") {
			continue
		}
		if !(strings.HasSuffix(n, ".go") && !IsOutput(n)) && !strings.HasSuffix(n, Ext) {
			continue
		}
		full := filepath.Join(dir, n)
		p.files = append(p.files, full)
		src, err := k.read(full)
		if err != nil {
			p.err = err
			return p
		}
		// The import block ends before any .mgo construct, so the Go
		// parser reads the imports of a .mgo file too.
		f, err := parser.ParseFile(token.NewFileSet(), n, src, parser.ImportsOnly)
		if err != nil {
			continue // the type pass reports it
		}
		for _, is := range f.Imports {
			ip, err := strconv.Unquote(is.Path.Value)
			if err != nil {
				continue
			}
			var rel string
			switch {
			case ip == k.modPath:
				rel = "."
			case strings.HasPrefix(ip, k.modPath+"/"):
				rel = strings.TrimPrefix(ip, k.modPath+"/")
			default:
				continue
			}
			d := filepath.Join(k.root, filepath.FromSlash(rel))
			if !seen[d] {
				seen[d] = true
				p.imports = append(p.imports, d)
			}
		}
	}
	// .mgo files the build knows that are not on disk (tests).
	for _, f := range k.mgo[dir] {
		if !slices.Contains(p.files, f.Name) {
			p.files = append(p.files, f.Name)
		}
	}
	sort.Strings(p.files)
	sort.Strings(p.imports)
	return p
}

// allDirs lists every package directory of the module.
func (k *keyer) allDirs() []string {
	var out []string
	_ = filepath.WalkDir(k.root, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		n := e.Name()
		if e.IsDir() {
			if p != k.root && (n == "testdata" || n == "vendor" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_")) {
				return filepath.SkipDir
			}
			if p != k.root {
				if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
					return filepath.SkipDir
				}
			}
			out = append(out, p)
		}
		return nil
	})
	return out
}
