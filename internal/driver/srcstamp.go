package driver

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Source stamps tie build/bin/marmot-backend and each runtime core library
// to the sources they were built from. backend/build.sh and the runtime/core
// Makefile write PRODUCT.src with scripts/srcstamp.sh: "src HASH rev REV".
// A build stops when the sources in the root hash to another HASH: a gate
// tree with an old backend and a new frontend fails in ways that point
// nowhere near the cause (an undefined llvm.returnaddress.p0 in the backend).
// MARMOT_MIXED=1 turns the check off for deliberate mixes.

// A srcPart is a build product and the sources it is built from. The dirs
// must match scripts/srcstamp.sh.
type srcPart struct {
	name string   // backend, runtime
	dirs []string // relative to the root
}

var (
	backendPart = srcPart{"backend", []string{"backend/CMakeLists.txt", "backend/include", "backend/lib", "backend/tools", "backend/tier0"}}
	runtimePart = srcPart{"runtime", []string{"runtime/core/Makefile", "runtime/core/include", "runtime/core/src", "runtime/core/gpu", "runtime/core/wasm", "runtime/core/race"}}
)

// srcFiles lists the files of a part as scripts/srcstamp.sh does: regular
// files, not under a test directory, not .md, sorted bytewise.
func (p srcPart) srcFiles(root string) ([]string, error) {
	var files []string
	for _, d := range p.dirs {
		err := filepath.WalkDir(filepath.Join(root, d), func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if !e.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if strings.Contains(rel, "/test/") || strings.HasSuffix(rel, ".md") {
				return nil
			}
			files = append(files, rel)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(files)
	return files, nil
}

// hasSources reports whether the root holds the sources of the part (a
// source tree, not an installed layout).
func (p srcPart) hasSources(root string) bool {
	return fileExists(filepath.Join(root, p.dirs[0]))
}

// srcHash is the source hash of the part in root. A fingerprint of the
// names, sizes and modification times keys a cache in build/cache, so an
// unchanged tree costs one walk with stats and no reads.
func (p srcPart) srcHash(root string) (string, error) {
	files, err := p.srcFiles(root)
	if err != nil {
		return "", err
	}
	fp := sha256.New()
	for _, f := range files {
		st, err := os.Stat(filepath.Join(root, f))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(fp, "%s %d %d\n", f, st.Size(), st.ModTime().UnixNano())
	}
	key := hex.EncodeToString(fp.Sum(nil))
	cache := filepath.Join(root, "build", "cache", "srcstamp-"+p.name)
	if b, err := os.ReadFile(cache); err == nil {
		if k, h, ok := strings.Cut(strings.TrimSpace(string(b)), " "); ok && k == key {
			return h, nil
		}
	}
	sum, err := contentHash(root, files)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err == nil {
		tmp := fmt.Sprintf("%s.%d", cache, os.Getpid())
		if os.WriteFile(tmp, []byte(key+" "+sum+"\n"), 0o644) == nil {
			_ = os.Rename(tmp, cache) // only a cache
		}
	}
	return sum, nil
}

// contentHash is the sha256 of the listing that sha256sum prints for the
// files ("HASH  path" lines), as scripts/srcstamp.sh hashes it.
func contentHash(root string, files []string) (string, error) {
	all := sha256.New()
	for _, f := range files {
		fh, err := os.Open(filepath.Join(root, f))
		if err != nil {
			return "", err
		}
		h := sha256.New()
		_, err = io.Copy(h, fh)
		fh.Close()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(all, "%x  %s\n", h.Sum(nil), f)
	}
	return hex.EncodeToString(all.Sum(nil)), nil
}

// srcStamp is a parsed PRODUCT.src file.
type srcStamp struct{ src, rev string }

func readSrcStamp(path string) (srcStamp, bool) {
	f, err := os.Open(path)
	if err != nil {
		return srcStamp{}, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return srcStamp{}, false
	}
	w := strings.Fields(sc.Text())
	if len(w) != 4 || w[0] != "src" || w[2] != "rev" {
		return srcStamp{}, false
	}
	return srcStamp{src: w[1], rev: w[3]}, true
}

// short is the first 12 characters of a hash.
func short(h string) string { return h[:min(12, len(h))] }

// StampState is one line of marmot doctor: a product, its stamp and
// whether the sources in the root match it.
type StampState struct {
	Product string // path of the product
	Status  string // match, mismatch, no stamp, no sources
	Detail  string
}

// stampFile is the stamp of a product: marmot-backend.src next to the
// backend, rtcore.src in the directory of a runtime core library (the
// runtime/core Makefile writes it for the library and its bitcode).
func stampFile(p srcPart, product string) string {
	if p.name == "runtime" {
		return filepath.Join(filepath.Dir(product), "rtcore.src")
	}
	return product + ".src"
}

// stampCheck compares the stamp of product with the sources of p in root.
func stampCheck(root string, p srcPart, product string) StampState {
	st := StampState{Product: product}
	s, ok := readSrcStamp(stampFile(p, product))
	if !ok {
		st.Status, st.Detail = "no stamp", "built before source stamps, or by hand"
		return st
	}
	if !p.hasSources(root) {
		st.Status, st.Detail = "no sources", "rev "+s.rev+" (src "+short(s.src)+")"
		return st
	}
	h, err := p.srcHash(root)
	if err != nil {
		st.Status, st.Detail = "no sources", err.Error()
		return st
	}
	if h == s.src {
		st.Status, st.Detail = "match", "rev "+s.rev+" (src "+short(s.src)+")"
		return st
	}
	st.Status = "mismatch"
	st.Detail = fmt.Sprintf("built from rev %s (src %s), the sources are rev %s (src %s)", s.rev, short(s.src), srcRev(root, p), short(h))
	return st
}

// srcRev is the revision of the sources of p in root, as srcstamp.sh
// writes it.
func srcRev(root string, p srcPart) string {
	out, err := exec.Command("git", "-C", root, "rev-parse", "--short=12", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	rev := strings.TrimSpace(string(out))
	if modified(root, p) {
		rev += "+modified"
	}
	return rev
}

// modified reports whether a git checkout has uncommitted changes in the
// sources of p.
func modified(root string, p srcPart) bool {
	out, err := exec.Command("git", append([]string{"-C", root, "status", "--porcelain", "--"}, p.dirs...)...).Output()
	return err == nil && len(strings.TrimSpace(string(out))) > 0
}

// checkSources stops a build whose backend or runtime core library is
// older than the sources in the root. A product without a stamp, or a root
// with uncommitted changes in those sources (work in progress: the runtime
// Makefile then builds into .work/rtcore), gets a -v line only.
func (b *build) checkSources() error {
	if os.Getenv("MARMOT_MIXED") == "1" {
		b.logf("MARMOT_MIXED=1: the source stamps of the backend and the runtime are not checked")
		return nil
	}
	type item struct {
		p       srcPart
		product string
		fix     string
	}
	var items []item
	if b.haveBackend() {
		items = append(items, item{backendPart, filepath.Join(b.cfg.Root, "build", "bin", "marmot-backend"), "backend/build.sh"})
	}
	if b.cfg.Emit == "exe" {
		if rt := b.rtLib("librtcore.a"); fileExists(rt) {
			items = append(items, item{runtimePart, rt, b.rtMake()})
		}
	}
	for _, it := range items {
		st := stampCheck(b.cfg.Root, it.p, it.product)
		switch st.Status {
		case "no stamp":
			b.logf("%s has no source stamp, so marmot cannot check it against its sources. Rebuild it with %s.", st.Product, it.fix)
		case "mismatch":
			if modified(b.cfg.Root, it.p) {
				b.logf("%s: %s. The sources have uncommitted changes, so marmot does not stop.", st.Product, st.Detail)
				continue
			}
			return fmt.Errorf("%s is older than its sources: %s. Rebuild it with %s in %s. MARMOT_MIXED=1 skips this check.", st.Product, st.Detail, it.fix, b.cfg.Root)
		}
	}
	return nil
}

// SourceStamps lists the stamp state of the backend and of every runtime
// core library in root, for marmot doctor.
func SourceStamps(root string) []StampState {
	var out []StampState
	if be := filepath.Join(root, "build", "bin", "marmot-backend"); fileExists(be) {
		out = append(out, stampCheck(root, backendPart, be))
	}
	libs, _ := filepath.Glob(filepath.Join(root, "build", "lib", "librtcore.a"))
	more, _ := filepath.Glob(filepath.Join(root, "build", "lib", "*", "librtcore.a"))
	for _, rt := range append(libs, more...) {
		out = append(out, stampCheck(root, runtimePart, rt))
	}
	return out
}
