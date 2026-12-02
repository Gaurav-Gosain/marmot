package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// -bincache DIR: built binaries are kept in DIR under a key of every input of the build, and a
// build with the same key copies the kept binary instead of building. A typical A-against-B run
// has A on main, which every bench of the day builds again (tuios -release: 4 to 5 GB of memory
// and minutes per build); a rerun builds nothing. The key holds, by content: the tree's
// build/bin, build/lib and lib (compiler, backend, runtime libraries, the Go sources marmot
// compiles), the program's directory, the package, the mode and its flags, the go command, and
// every GO*, CGO_* and MARMOT_* variable the build sees (the process's, perfcmp's own and the
// side's -a-env or -b-env). A kept binary is a byte copy of an earlier build of the same inputs,
// so the comparison stays valid.

var (
	flBinCache    = flag.String("bincache", "", "keep built binaries in this directory, keyed by every input of the build, and reuse them (default: off)")
	flBinCacheMax = flag.Int("bincache-max", 20, "GB the -bincache directory may hold; the oldest binaries go first")
)

var treeSigs sync.Map // root -> signature of its build/bin, build/lib and lib

// treeSig hashes the contents of root's build/bin, build/lib and lib.
func treeSig(root string) (string, error) {
	if v, ok := treeSigs.Load(root); ok {
		return v.(string), nil
	}
	h := sha256.New()
	for _, sub := range []string{"build/bin", "build/lib", "lib"} {
		if err := hashTree(h, filepath.Join(root, sub), sub); err != nil {
			return "", err
		}
	}
	s := hex.EncodeToString(h.Sum(nil))
	treeSigs.Store(root, s)
	return s, nil
}

// hashTree writes the relative path and content of every regular file below dir (following
// symbolic links to files, as the build does) into h, in path order. A missing dir adds a marker.
func hashTree(h io.Writer, dir, name string) error {
	if _, err := os.Stat(dir); err != nil {
		fmt.Fprintf(h, "%s missing\n", name)
		return nil
	}
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "cache") && p != dir {
			return filepath.SkipDir // build/cache is marmot's object cache, not an input
		}
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files)
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		rel, _ := filepath.Rel(dir, f)
		fmt.Fprintf(h, "%s/%s %d\n", name, rel, st.Size())
		fh, err := os.Open(f)
		if err != nil {
			return err
		}
		_, err = io.Copy(h, fh)
		fh.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// binKey is the key of one build: tree, program, mode, arguments, the go command and the
// environment's build variables.
func binKey(root, dir, pkg, mode string, args, env []string) (string, error) {
	ts, err := treeSig(root)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "bincache v1\ntree %s\npkg %s\nmode %s\nargs %q\n", ts, pkg, mode, args)
	if err := hashTree(h, dir, "prog"); err != nil {
		return "", err
	}
	if p, err := exec.LookPath("go"); err == nil {
		st, _ := os.Stat(p)
		fmt.Fprintf(h, "go %s %d %d\n", p, st.Size(), st.ModTime().UnixNano())
	}
	// The last value of a variable wins, as in exec.Cmd.Env.
	last := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GO") || strings.HasPrefix(k, "CGO_") || strings.HasPrefix(k, "MARMOT_") {
			last[k] = v
		}
	}
	keys := make([]string, 0, len(last))
	for k := range last {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(h, "env %s=%s\n", k, last[k])
	}
	return hex.EncodeToString(h.Sum(nil))[:32], nil
}

// cacheGet copies the kept binary of key to bin; ok reports a hit.
func cacheGet(dir, key, bin string) (bool, error) {
	src := filepath.Join(dir, key)
	if _, err := os.Stat(src); err != nil {
		return false, nil
	}
	if err := copyFile(src, bin); err != nil {
		return false, err
	}
	now := time.Now()
	os.Chtimes(src, now, now) // the trim keeps recently used binaries
	return true, nil
}

// cachePut keeps a copy of bin under key (a temporary name, then a rename), then trims dir to
// maxGB by removing the oldest binaries.
func cachePut(dir, key, bin string, maxGB int) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".tmp-"+key)
	if err := copyFile(bin, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, key)); err != nil {
		return err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type kept struct {
		path string
		size int64
		mod  time.Time
	}
	var all []kept
	var total int64
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if st, err := e.Info(); err == nil {
			all = append(all, kept{filepath.Join(dir, e.Name()), st.Size(), st.ModTime()})
			total += st.Size()
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].mod.Before(all[j].mod) })
	for _, k := range all {
		if total <= int64(maxGB)<<30 {
			break
		}
		if os.Remove(k.path) == nil {
			total -= k.size
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, st.Mode().Perm()|0o100)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
