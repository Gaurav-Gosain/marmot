package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixVerificationRestore(t *testing.T) {
	t.Setenv("GOWORK", "off")
	dir := t.TempDir()
	putFixFile(t, dir, "go.mod", "module example.org/p\n\ngo 1.26\n")
	const old = "package p\nvar   X=3\n"
	file := putFixFile(t, dir, "a.go", old)
	defer os.Chmod(file, 0644)
	putFixFile(t, dir, "a_test.go", `package p

import (
 "os"
 "testing"
)

func TestA(t *testing.T) {
 os.Chmod("a.go", 0444)
 t.Fail()
}
`)
	r, err := Fix(FixOptions{Dir: dir, Only: []string{"fmt"}, Test: true, CacheDir: t.TempDir()})
	backups, _ := filepath.Glob(filepath.Join(dir, ".marmot-fix-*"))
	if err == nil || !strings.Contains(err.Error(), file) || len(backups) != 1 || !strings.Contains(err.Error(), backups[0]) || fixText(t, backups[0]) != old {
		t.Fatalf("result %+v, error %v, backups %v", r, err, backups)
	}
}

func TestFixUpgradeRestoresOnTypeError(t *testing.T) {
	t.Setenv("GOWORK", "off")
	dir := t.TempDir()
	const original = "module example.org/p\n\ngo 1.24\n"
	mod := putFixFile(t, dir, "go.mod", original)
	putFixFile(t, dir, "a.go", "package p\nvar X = missing\n")
	_, err := Fix(FixOptions{Dir: dir, Upgrade: "go1.25", CacheDir: t.TempDir()})
	if err == nil || fixText(t, mod) != original {
		t.Fatalf("failed upgrade: %v, go.mod %s", err, fixText(t, mod))
	}
}
