package driver

import (
	"bufio"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// Large packages are generated as several modules (codegen.GenerateParts),
// so that their generation and their backend jobs run in parallel. The
// first part's module is the package's module; the others come after every
// package's first module. In the MLIR cache, part c of the package with key
// k has key partKey(k, esc, c), and the first part's text starts with a line
// "// marmot parts N". esc is the escHeader hash of the first part (escSum):
// k does not cover the escape tags, so a build with other tags has other
// parts under the same k. Without esc in the name, such a build that ended
// before it wrote its first part left the old first part with a new part.
//
//	MARMOT_PART_INSTRS  SSA instructions per part (default 40000; 0: no parts)

const partsHeader = "// marmot parts "
const instancePrefix = "instances-"

// instancePart limits the experiment to the normal development pipeline.
// The switch participates in writeNoFlags, including for package cache hits.
func (b *build) instancePart() bool {
	return os.Getenv("MARMOT_INSTANCE_PART") != "0" && b.goarch == "amd64" &&
		b.cfg.Emit == "exe" && b.cfg.GPU == "" && b.incr && b.tier0() && b.partInstrs() > 0
}

// moduleJobKey passes the digest to the tier 1 spooler on both job paths.
// The backend strips this suffix before computing the tier 0 key.
func (b *build) moduleJobKey(i int, key string, m *codegen.Module) string {
	// As on the streaming path, hash the actual text of a private
	// spill. It may have no corresponding cache entry or paired pin.
	if filepath.Dir(m.Path) == b.work {
		return ""
	}
	k := b.textKey(i, key)
	if m.InstanceKey != "" {
		k += "+" + m.InstanceKey
	}
	return k
}

// partInstrs is the size of a part in SSA instructions, or 0.
func (b *build) partInstrs() int {
	if b.wpo() || b.cfg.Dialect == "go" || (b.cfg.Emit != "exe" && b.cfg.Emit != "obj") {
		return 0
	}
	if v, err := strconv.Atoi(os.Getenv("MARMOT_PART_INSTRS")); err == nil {
		return v
	}
	return 40000
}

func partKey(k, esc string, c int) string {
	key := fmt.Sprintf("%s-p%d", k, c)
	if esc != "" {
		key += "-e" + esc
	}
	return key
}

// A partID names a part: part c (from 1) of the package with index pkg.
// The instances module (home.go) comes after every part.
type partID struct{ pkg, part int }

var instancesPart = partID{math.MaxInt, 0}

// addPart appends a module after the first modules. An instance digest
// identifies the part for linking only. The backend hashes its text.
func (b *build) addPart(m codegen.Module, key string, n int, id partID) {
	b.partMu.Lock()
	if strings.HasPrefix(key, instancePrefix) {
		// Equal text must link only once. Tier zero's fallback promotes
		// private constants to hidden globals named from the same digest.
		// Use the first package in link order, independent of scheduling.
		if j, ok := b.instanceIndex[key]; ok {
			if id.pkg < b.partIDs[j].pkg {
				b.partIDs[j] = id
			}
			b.partMu.Unlock()
			return
		}
		if b.instanceIndex == nil {
			b.instanceIndex = make(map[string]int)
		}
		b.instanceIndex[key] = len(b.parts)
		key = "" // the backend hashes the pinned text
	}
	i := len(b.parts)
	b.parts = append(b.parts, m)
	b.partKeys = append(b.partKeys, key)
	b.partIDs = append(b.partIDs, id)
	b.partMu.Unlock()
	if b.stream != nil && m.Path != "" {
		b.stream.send(n+i, m.Path, key, m.Name)
	}
}

// spillParts writes the module of package i and its other parts, if any.
// Parts that spillPart wrote already (GenerateParts calls it as each part is
// done) have a Path and no text, and are left as they are.
// failed is shared with those spillPart calls.
func (b *build) spillParts(i int, m *codegen.Module, parts []codegen.Module, cacheable bool, failed *atomic.Bool, keys []string, n int) error {
	if len(parts) == 0 {
		return b.spill(i, m, cacheable, keys)
	}
	// Part zero is the package's cache entry point. A fallback in any
	// part, including a helper emitted last, makes it private as well.
	for i := range parts {
		if parts[i].FellBack {
			m.FellBack = true
			break
		}
	}
	cacheable = cacheable && !m.FellBack
	if len(parts) == 1 && parts[0].InstancePart {
		// Name this part by its complete text. The first part commits to
		// those bytes, even if a different build replaces its cache entry.
		// Hash before Spilled returns the chunks to the pool.
		pm := &parts[0]
		h := sha256.New()
		// Hash the same type aliases that the module writer emits.
		if err := writeAliasSegs(h, pm.Text.Segments()); err != nil {
			return err
		}
		key := instancePrefix + hex.EncodeToString(h.Sum(nil))
		var path string
		if cacheable {
			var ok bool
			path, ok = b.cachedInstance(key)
			if !ok {
				path = b.saveModule(key, "", pm.Text.Segments())
			}
		}
		if path != "" {
			pm.Spilled(path)
			m.InstanceKey = key
			m.Text.Prepend(partsHeader + "2 " + key + "\n")
		} else {
			// The private file still defines the same hidden globals. Share
			// its link slot, but never advertise a pair to the tier 1 worker.
			if err := b.spillPart(i, 1, pm, false, failed, keys, n); err != nil {
				return err
			}
			m.Text.Prepend(partsHeader + "2\n")
		}
		b.addPart(*pm, key, n, partID{i, 1})
		return b.spill(i, m, path != "", keys)
	}
	m.Text.Prepend(partsHeader + strconv.Itoa(len(parts)+1) + "\n")
	// Register the parts in part order, as before parts were written early: the
	// order of b.parts reaches the output (pc table, relocations), so it must
	// not follow the order in which the parts' generation finished.
	for c := range parts {
		if err := b.registerPart(i, c+1, &parts[c], cacheable, failed, keys, n); err != nil {
			return err
		}
	}
	// The first part last: a cached first part means every part is cached.
	return b.spill(i, m, cacheable && !failed.Load(), keys)
}

// spillPart writes part c (from 1) of package i as soon as it is generated and
// drops its text: to the MLIR cache when the package is cacheable and no part
// failed to save there (failed), else to a file of its own in the work
// directory. A failed save or fallback sets failed. Later parts and the first part
// go to the work directory. registerPart adds the part to the build later, in
// part order.
func (b *build) spillPart(i, c int, pm *codegen.Module, cacheable bool, failed *atomic.Bool, keys []string, n int) error {
	// This callback runs before the other parts have finished. Never
	// publish a fallback, even briefly under a previous package header.
	if pm.FellBack {
		failed.Store(true)
	}
	if cacheable && !failed.Load() {
		if p := b.saveModule(partKey(keys[i], b.escSum(i), c), "", pm.Text.Segments()); p != "" {
			pm.Spilled(p)
			return nil
		}
		failed.Store(true)
	}
	p := filepath.Join(b.work, fmt.Sprintf("p%03d-%d.mlir", i, c))
	if err := writeModuleFile(p, nil, pm.Text.Segments()); err != nil {
		return err
	}
	pm.Spilled(p)
	return nil
}

// registerPart adds part c (from 1) of package i to the build's modules, writing
// it first if spillPart has not: a part in the MLIR cache with its key, else as
// the work directory's next m%03d.mlir (a part spillPart wrote there is renamed).
func (b *build) registerPart(i, c int, pm *codegen.Module, cacheable bool, failed *atomic.Bool, keys []string, n int) error {
	if pm.Text != nil {
		if err := b.spillPart(i, c, pm, cacheable, failed, keys, n); err != nil {
			return err
		}
	}
	if filepath.Dir(pm.Path) != b.work {
		var key string
		if cacheable {
			key = b.textKey(i, partKey(keys[i], b.escSum(i), c))
		}
		b.addPart(*pm, key, n, partID{i, c})
		return nil
	}
	b.partMu.Lock()
	j := n + len(b.parts)
	b.parts = append(b.parts, codegen.Module{})
	b.partKeys = append(b.partKeys, "")
	b.partIDs = append(b.partIDs, partID{i, c})
	b.partMu.Unlock()
	p := filepath.Join(b.work, fmt.Sprintf("m%03d.mlir", j))
	if err := os.Rename(pm.Path, p); err != nil {
		return err
	}
	pm.Path = p
	b.partMu.Lock()
	b.parts[j-n] = *pm
	b.partMu.Unlock()
	if b.stream != nil {
		b.stream.send(j, p, "", pm.Name)
	}
	return nil
}

// partOrder links parts in package and part order (linkOrder), by default;
// MARMOT_PART_ORDER=0 links them in module number order.
var partOrder = os.Getenv("MARMOT_PART_ORDER") != "0"

// linkOrder puts the objects of the parts (after the n first modules) in
// package and part order. Parts get their module numbers as their
// packages finish generating, in parallel, so that order changes from run
// to run; the link order (and with it the layout of the binary and the pc
// table's fragment list) must not.
func (b *build) linkOrder(objs []string, n int) []string {
	if len(objs) != n+len(b.partIDs) {
		return objs // not one object per module (-emit llvm)
	}
	idx := make([]int, len(b.partIDs))
	for k := range idx {
		idx[k] = k
	}
	slices.SortStableFunc(idx, func(x, y int) int {
		a, c := b.partIDs[x], b.partIDs[y]
		if a.pkg != c.pkg {
			return cmp.Compare(a.pkg, c.pkg)
		}
		return cmp.Compare(a.part, c.part)
	})
	out := slices.Clone(objs[:n])
	for _, k := range idx {
		out = append(out, objs[n+k])
	}
	return out
}

// maxModuleParts bounds the parts line of a cached module: a package is
// split into far fewer parts than this.
const maxModuleParts = 1 << 16

// parseModuleHeader reads the header lines of a cached module: the escape
// tags (escHeader), then the number of parts (partsHeader, 1 without the
// line). An instance part adds its content key to the count. A bad header makes the
// entry a miss (ok false): read as 0 it gave the module without its other
// parts as a hit.
func parseModuleHeader(r *bufio.Reader) (esc string, nparts int, instanceKey string, ok bool) {
	nparts = 1
	for range 2 {
		line, _ := r.ReadString('\n')
		if rest, found := strings.CutPrefix(line, escHeader); found {
			esc = strings.TrimSpace(rest)
		} else if rest, found := strings.CutPrefix(line, partsHeader); found {
			if nparts != 1 || instanceKey != "" {
				return "", 0, "", false
			}
			count, key, hasKey := strings.Cut(strings.TrimSpace(rest), " ")
			if hasKey {
				digest, found := strings.CutPrefix(key, instancePrefix)
				if count != "2" || !found || len(digest) != 2*sha256.Size {
					return "", 0, "", false
				}
				if _, err := hex.DecodeString(digest); err != nil {
					return "", 0, "", false
				}
				instanceKey = key
			}
			n, err := strconv.Atoi(count)
			if err != nil || n < 1 || n > maxModuleParts {
				return "", 0, "", false
			}
			nparts = n
		} else {
			break
		}
	}
	return esc, nparts, instanceKey, true
}

// cachedParts returns the cached MLIR files of the package with key k:
// its module, then its other parts.
func (b *build) cachedParts(k string) (paths []string, esc string, instanceKey string, ok bool) {
	path, ok := b.cachedModule(k)
	if !ok {
		return nil, "", "", false
	}
	// The header lines: the escape tags (escHeader), then the parts.
	f, err := os.Open(path)
	if err != nil {
		return nil, "", "", false
	}
	esc, nparts, key, ok := parseModuleHeader(bufio.NewReader(f))
	_ = f.Close()
	if !ok {
		return nil, "", "", false
	}
	paths = []string{path}
	for c := 1; c < nparts; c++ {
		var p string
		if key != "" {
			p, ok = b.cachedInstance(key)
		} else {
			p, ok = b.cachedModule(partKey(k, esc, c))
		}
		if !ok {
			return nil, "", "", false
		}
		paths = append(paths, p)
	}
	if cacheChaos == "nopin" && rootdir.PinHook != nil {
		// The race window: after the lookup and the header read, before
		// the backend opens the file. A hook right after the lookup made a
		// removed entry a miss (no header, so other escape tags, so a
		// rebuild), and the control passed on a fast machine.
		for _, p := range paths {
			rootdir.PinHook(p)
		}
	}
	return paths, esc, key, true
}

// A stale part accompanied by its own valid check file must still match
// the content key recorded in the package header.
func (b *build) cachedInstance(key string) (verified string, valid bool) {
	path, ok := b.cachedModule(key)
	// A rejected lookup owns a private pin that no reader has seen.
	// Leave the canonical basename free for a repaired entry.
	if path != "" && b.pins != nil && cacheChaos != "nopin" {
		defer func() {
			if !valid {
				_ = os.Remove(path)
			}
		}()
	}
	if !ok {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil || key != instancePrefix+hex.EncodeToString(h.Sum(nil)) {
		return "", false
	}
	return path, true
}
