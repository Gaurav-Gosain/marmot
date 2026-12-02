package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A backend whose stamp hashes other sources than the root holds stops
// the build and names the product. MARMOT_MIXED=1, a product without a
// stamp, and uncommitted changes (no git here: not modified) behave as
// the design says.
func TestCheckSources(t *testing.T) {
	root := t.TempDir()
	write := func(rel, s string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("backend/CMakeLists.txt", "project(x)\n")
	write("backend/lib/a.cpp", "int a;\n")
	write("backend/tier0/test/t.cpp", "test only\n")
	write("backend/lib/NOTES.md", "notes\n")
	write("build/bin/marmot-backend", "")
	h, err := backendPart.srcHash(root)
	if err != nil {
		t.Fatal(err)
	}
	write("build/bin/marmot-backend.src", "src "+h+" rev abc\n")
	t.Setenv("MARMOT_NO_BACKEND", "")
	t.Setenv("MARMOT_MIXED", "")
	b := &build{cfg: Config{Root: root, Emit: "obj"}}
	if err := b.checkSources(); err != nil {
		t.Fatalf("matching stamp: %v", err)
	}
	// Tests and notes are not inputs.
	write("backend/tier0/test/t.cpp", "changed test\n")
	write("backend/lib/NOTES.md", "changed notes\n")
	if err := b.checkSources(); err != nil {
		t.Fatalf("test and .md change: %v", err)
	}
	write("backend/lib/a.cpp", "int a, b;\n")
	err = b.checkSources()
	if err == nil || !strings.Contains(err.Error(), filepath.Join(root, "build/bin/marmot-backend")+" is older than its sources") || !strings.Contains(err.Error(), "MARMOT_MIXED=1") {
		t.Fatalf("changed source: err = %v", err)
	}
	t.Setenv("MARMOT_MIXED", "1")
	if err := b.checkSources(); err != nil {
		t.Fatalf("MARMOT_MIXED=1: %v", err)
	}
	t.Setenv("MARMOT_MIXED", "")
	os.Remove(filepath.Join(root, "build/bin/marmot-backend.src"))
	if err := b.checkSources(); err != nil {
		t.Fatalf("no stamp: %v", err)
	}
	if s := SourceStamps(root); len(s) != 1 || s[0].Status != "no stamp" {
		t.Fatalf("SourceStamps = %+v", s)
	}
	// A runtime library's stamp is rtcore.src in its directory, as the
	// Makefile writes it.
	write("runtime/core/Makefile", "all:\n")
	write("runtime/core/src/a.c", "int a;\n")
	write("build/lib/linux-arm64-musl/librtcore.a", "")
	rh, err := runtimePart.srcHash(root)
	if err != nil {
		t.Fatal(err)
	}
	write("build/lib/linux-arm64-musl/rtcore.src", "src "+rh+" rev abc\n")
	for _, s := range SourceStamps(root) {
		if strings.HasSuffix(s.Product, "librtcore.a") && s.Status != "match" {
			t.Errorf("runtime stamp: %+v", s)
		}
	}
}

// The cache keyed by the fingerprint must not hide a change of content
// with the same size: the time changes.
func TestSrcHashCache(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "runtime/core/src/a.c")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("aaaa"), 0o644)
	h1, err := runtimePart.srcHash(root)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(p, []byte("bbbb"), 0o644)
	later := time.Now().Add(2 * time.Second)
	os.Chtimes(p, later, later)
	h2, _ := runtimePart.srcHash(root)
	if h1 == h2 {
		t.Fatal("same hash after a change")
	}
	if h3, _ := runtimePart.srcHash(root); h3 != h2 {
		t.Fatal("cached hash differs")
	}
}

// srcstamp.sh touch gives a changed file a new time even when it came with
// an older one (a git archive), so make and ninja rebuild from it.
func TestSrcStampTouch(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	real, _ := filepath.Abs("../../scripts/srcstamp.sh")
	script, err := os.ReadFile(real)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "scripts"), 0o755)
	os.WriteFile(filepath.Join(root, "scripts/srcstamp.sh"), script, 0o755)
	a := filepath.Join(root, "runtime/core/src/a.c")
	c := filepath.Join(root, "runtime/core/src/c.c")
	os.MkdirAll(filepath.Dir(a), 0o755)
	os.WriteFile(a, []byte("int a;\n"), 0o644)
	os.WriteFile(c, []byte("int c;\n"), 0o644)
	list, stamp := filepath.Join(root, "list"), filepath.Join(root, "rtcore.src")
	sh := func(args ...string) {
		t.Helper()
		cmd := exec.Command("sh", append([]string{filepath.Join(root, "scripts/srcstamp.sh")}, args...)...)
		cmd.Env = append(os.Environ(), "MARMOT_SRC_REV=test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("srcstamp.sh %v: %v\n%s", args, err, out)
		}
	}
	sh("write", "runtime", list, stamp)
	if s, ok := readSrcStamp(stamp); !ok || s.rev != "test" {
		t.Fatalf("stamp = %+v, %v", s, ok)
	}
	old := time.Now().Add(-48 * time.Hour)
	os.WriteFile(a, []byte("int a, b;\n"), 0o644)
	os.Chtimes(a, old, old)
	os.Chtimes(c, old, old)
	sh("touch", "runtime", list)
	sa, _ := os.Stat(a)
	sc, _ := os.Stat(c)
	if !sa.ModTime().After(old.Add(time.Hour)) {
		t.Errorf("a.c changed and kept its old time")
	}
	if sc.ModTime().After(old.Add(time.Hour)) {
		t.Errorf("c.c did not change and was touched")
	}
}

// scripts/srcstamp.sh and srcHash agree on the real tree. A drift between
// the two makes every build stop (or none).
func TestSrcStampScript(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	for _, p := range []srcPart{backendPart, runtimePart} {
		out, err := exec.Command("sh", filepath.Join(root, "scripts/srcstamp.sh"), p.name).CombinedOutput()
		if err != nil {
			t.Fatalf("srcstamp.sh %s: %v\n%s", p.name, err, out)
		}
		w := strings.Fields(string(out))
		files, err := p.srcFiles(root)
		if err != nil {
			t.Fatal(err)
		}
		h, err := contentHash(root, files) // not the cache
		if err != nil {
			t.Fatal(err)
		}
		if len(w) != 4 || w[1] != h {
			t.Errorf("%s: srcstamp.sh says %q, srcHash %s", p.name, out, h)
		}
	}
}
