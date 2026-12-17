package driver

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// The runtime library's make writes rtcore.ck next to librtcore.a
// (scripts/srcstamp.sh check): the sha256 and size of the files the link
// reads. checkRuntimeLib checks them before a build links them: a library
// cut short or changed failed the link, or linked wrong code. A full hash
// runs once per change of the files: after it, the sizes and modification
// times it saw are kept in build/cache/rtck (a trailer-checked entry), and
// a build whose files still have them skips the hash.

// checkRuntimeLib checks the runtime library of the build against its
// rtcore.ck. A damaged host or cross library is built again by RuntimeAdd
// (a new directory renamed in, so a build that links the old one meanwhile
// is not hurt); a damaged variant (race, trace, snapshot) stops the build
// with the command that rebuilds it.
func (b *build) checkRuntimeLib() error {
	if b.cfg.Emit != "exe" {
		return nil
	}
	lib := b.rtLib("librtcore.a")
	if !fileExists(lib) {
		return nil // the build says what is missing later
	}
	dir := filepath.Dir(lib)
	bad := runtimeLibDamaged(b.cfg.Root, dir)
	if bad == "" {
		return nil
	}
	if dir != RuntimeDir(b.cfg.Root, b.goos, b.goarch, b.cfg.Static) {
		return fmt.Errorf("the runtime library in %s is damaged: %s. Rebuild it with %q in %s.", dir, bad, b.rtMake(), b.cfg.Root)
	}
	b.logf("the runtime library in %s is damaged: %s. Building it again.", dir, bad)
	if _, err := RuntimeAdd(b.cfg.Root, b.goos, b.goarch, b.cfg.Static, func(s string) { b.logf("%s", s) }); err != nil {
		return fmt.Errorf("the runtime library in %s is damaged (%s), and building it again failed: %v", dir, bad, err)
	}
	if bad := runtimeLibDamaged(b.cfg.Root, dir); bad != "" {
		return fmt.Errorf("the runtime library in %s is still damaged after a new build: %s", dir, bad)
	}
	return nil
}

// runtimeLibDamaged returns what is wrong with the files of the runtime
// library in dir that its rtcore.ck lists, or "" when they match (or there
// is no rtcore.ck: a library built before the check).
func runtimeLibDamaged(root, dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "rtcore.ck"))
	if err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(dir))
	seenPath := filepath.Join(root, "build", "cache", "rtck", hex.EncodeToString(sum[:8]))
	seen := ""
	if s, ok := rootdir.ReadEntry(seenPath); ok {
		seen = string(s)
	}
	var now strings.Builder
	now.WriteString(string(data)) // the record is of this rtcore.ck
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if len(f) != 3 {
			return "rtcore.ck: a line without hash, size and name"
		}
		p := filepath.Join(dir, f[2])
		st, err := os.Stat(p)
		if err != nil {
			return f[2] + " is missing"
		}
		if strconv.FormatInt(st.Size(), 10) != f[1] {
			return fmt.Sprintf("%s has %d bytes, rtcore.ck says %s", f[2], st.Size(), f[1])
		}
		key := fmt.Sprintf("%s %d %d\n", f[2], st.Size(), st.ModTime().UnixNano())
		// A file changed within the last seconds can change again with
		// the same time on a coarse clock: it is hashed until it is older.
		if time.Since(st.ModTime()) > 2*time.Second {
			now.WriteString(key)
		}
		if seen != "" && strings.HasPrefix(seen, string(data)) && strings.Contains(seen[len(data):], key) {
			continue
		}
		h, err := fileSHA256(p)
		if err != nil {
			return f[2] + ": " + err.Error()
		}
		if h != f[0] {
			return f[2] + " does not match its sha256 in rtcore.ck"
		}
	}
	if now.String() != seen {
		_ = rootdir.WriteEntry(seenPath, []byte(now.String())) // only spares the next hash
	}
	return ""
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read only
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
