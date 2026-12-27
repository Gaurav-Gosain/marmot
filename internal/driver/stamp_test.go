package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

func TestCopyExe(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "build"), filepath.Join(dir, "out")
	want := bytes.Repeat([]byte("executable\x00"), 10000)
	if err := os.WriteFile(src, want, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyExe(src, dst); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(dst); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && st.Mode()&0o100 == 0 {
		t.Error("the copy is not executable")
	}
	// The cache and output must be independent. A failed replacement
	// must leave the last complete output in place.
	if err := os.Truncate(src, 0); err != nil {
		t.Fatal(err)
	}
	if err := copyExe(filepath.Join(dir, "missing"), dst); err == nil {
		t.Fatal("copy of missing file succeeded")
	}
	if got, err := os.ReadFile(dst); err != nil {
		t.Fatal(err)
	} else if !bytes.Equal(got, want) {
		t.Error("the executable changed")
	}
}

// A new MARMOT_* switch changes the cache keys without being listed anywhere;
// paths and limits do not.
func TestSwitchesInKeys(t *testing.T) {
	key := func() string {
		var b strings.Builder
		writeNoFlags(&b)
		return b.String()
	}
	t.Setenv("MARMOT_SOME_NEW_SWITCH", "")
	t.Setenv("MARMOT_MAX_JOBS", "2")
	base := key()
	t.Setenv("MARMOT_SOME_NEW_SWITCH", "1")
	if key() == base {
		t.Errorf("a code switch did not change the key")
	}
	t.Setenv("MARMOT_SOME_NEW_SWITCH", "")
	t.Setenv("MARMOT_MAX_JOBS", "4")
	if key() != base {
		t.Errorf("MARMOT_MAX_JOBS changed the key")
	}
}

// A file an overlay adds or replaces is keyed by its contents: two builds
// whose overlays give the same path different contents must not share
// cached modules (the path has the same signature on disk both times).
func TestOverlayInSourceKey(t *testing.T) {
	key := func(src string) string {
		f := "/nonexistent/pkg/x_test.go"
		b := &build{cfg: Config{Overlay: map[string][]byte{f: []byte(src)}}, keyMemo: map[string]string{}, keyBase: "base"}
		return b.srcKeyLocked(&packages.Package{PkgPath: "p", GoFiles: []string{f}})
	}
	if key("package p // A") == key("package p // B") {
		t.Error("overlays with different contents give the same package key")
	}
	if key("package p // A") != key("package p // A") {
		t.Error("the same overlay gives different package keys")
	}
}
