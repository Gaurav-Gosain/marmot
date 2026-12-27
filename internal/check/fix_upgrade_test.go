package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixUpgradeWorkspace(t *testing.T) {
	for _, linked := range []bool{true, false} {
		root := t.TempDir()
		a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
		t.Setenv("GOWORK", putFixFile(t, root, "go.work", "go 1.26\nuse (\n "+a+"\n ./b\n)\n"))
		putFixFile(t, a, "a.go", "package a\n")
		putFixFile(t, b, "b.go", "package b\n")
		const old = "module example.org/a\n\ngo 1.24\n"
		real := putFixFile(t, a, "go.mod", old)
		decoy := putFixFile(t, filepath.Join(root, a), "go.mod", old)
		second := putFixFile(t, b, "go.mod", "module example.org/b\n\ngo 1.24\n")
		if linked {
			vendor := filepath.Join(b, "vendor", "example.org", "b")
			if err := os.MkdirAll(vendor, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(second, filepath.Join(vendor, "go.mod")); err != nil {
				t.Fatal(err)
			}
		}
		_, err := Fix(FixOptions{Dir: a, Only: []string{"fmt"}, Upgrade: "go1.25", CacheDir: t.TempDir()})
		if linked {
			if err == nil || !strings.Contains(err.Error(), "hard links") {
				t.Errorf("missing hard link error: %v", err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
		if fixText(t, decoy) != old {
			t.Error("changed a module outside the workspace")
		}
		for _, p := range []string{real, second} {
			if got := fixText(t, p); strings.Contains(got, "go 1.25") == linked {
				t.Errorf("linked=%v: %s contains %q", linked, p, got)
			}
		}
	}
}

func TestFixUpgradePreflight(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOWORK", putFixFile(t, dir, "go.work", "go 1.26\nuse (\n ./a\n ./b\n)\n"))
	const old = "module example.org/a\n\ngo 1.24\n"
	a := putFixFile(t, dir, "a/go.mod", old)
	b := putFixFile(t, dir, "b/go.mod", "invalid directive\n")
	opts := FixOptions{Dir: dir, Upgrade: "go1.25", Only: []string{"fmt"}, CacheDir: t.TempDir()}
	if _, err := Fix(opts); err == nil || fixText(t, a) != old {
		t.Fatalf("invalid second module: %v", err)
	}
	const current = "module example.org/b\n\ngo 1.26\n"
	putFixFile(t, dir, "b/go.mod", current)
	putFixFile(t, dir, "a/a.go", "package a\n")
	putFixFile(t, dir, "b/b.go", "package b\n")
	if _, err := Fix(opts); err != nil || fixText(t, b) != current || !strings.Contains(fixText(t, a), "go 1.25") {
		t.Fatalf("upgrade with newer module: %v", err)
	}
}
