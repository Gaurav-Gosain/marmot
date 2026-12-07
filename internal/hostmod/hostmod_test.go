package hostmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Retry: a -modfile only for a go list that names a missing host package, in a module that
// needs the host module.
func TestRetry(t *testing.T) {
	t.Setenv("GOWORK", "off")
	root := t.TempDir()
	for _, d := range []string{"web/fetch", "workers", "internal/hostcall", "build/cache"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mod := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(mod, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(mod, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/x\n\ngo 1.24\n")
	missing := `"Err": "no required module provides package ` + Module + `/web/fetch; to add it"`
	if f := Retry(mod, root, nil, `{"ImportPath": "example.com/x"}`); f != "" {
		t.Errorf("no host package named: %s", f)
	}
	if f := Retry(mod, root, nil, `cannot find `+Module+`/internal/hostcall`); f != "" {
		t.Errorf("an internal package named: %s", f)
	}
	if f := Retry(mod, "", nil, missing); f != "" {
		t.Errorf("no root: %s", f)
	}
	if f := Retry(mod, root, []string{"GOFLAGS=-modfile=/x/go.mod"}, missing); f != "" {
		t.Errorf("GOFLAGS sets -modfile: %s", f)
	}
	f := Retry(mod, root, nil, missing)
	if !strings.HasPrefix(f, "-modfile=") {
		t.Fatalf("a missing host package: %q", f)
	}
	data, err := os.ReadFile(strings.TrimPrefix(f, "-modfile="))
	if err != nil || !strings.Contains(string(data), "require "+Module+" v0.0.0") || !strings.Contains(string(data), "replace "+Module+" =>") {
		t.Errorf("the go.mod: %s %v", data, err)
	}
	if b, _ := os.ReadFile(filepath.Join(mod, "go.mod")); string(b) != "module example.com/x\n\ngo 1.24\n" {
		t.Errorf("the module's own go.mod changed: %s", b)
	}
	// a module that requires marmot lists its own way
	write("go.mod", "module example.com/x\n\ngo 1.24\n\nrequire "+Module+" v0.1.0\n")
	if f := Retry(mod, root, nil, missing); f != "" {
		t.Errorf("a module that requires marmot: %s", f)
	}
	// a vendored module: its vendor/modules.txt lists no marmot (inconsistent vendoring)
	write("go.mod", "module example.com/x\n\ngo 1.24\n")
	write("vendor/modules.txt", "")
	if f := Retry(mod, root, nil, missing); f != "" {
		t.Errorf("a vendored module: %s", f)
	}
}
