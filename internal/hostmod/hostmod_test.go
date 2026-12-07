package hostmod

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/mod/modfile"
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

// ModFile from many goroutines at once (one language server serves several clients) against
// a fresh base: every caller gets a whole go.mod and a host module whose links resolve.
func TestModFileConcurrent(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("MARMOT_GOCACHE", filepath.Join(t.TempDir(), "gocache"))
	root := t.TempDir()
	for _, d := range []string{"web/fetch", "workers", "internal/hostcall"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for round := range 4 {
		mod := t.TempDir()
		text := "module example.com/c\n\ngo 1.24\n"
		if err := os.WriteFile(filepath.Join(mod, "go.mod"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		paths := make([]string, 8)
		errs := make([]error, 8)
		for i := range 8 {
			wg.Go(func() { paths[i], errs[i] = ModFile(mod, root, "") })
		}
		wg.Wait()
		for i := range 8 {
			if errs[i] != nil || paths[i] == "" || paths[i] != paths[0] {
				t.Fatalf("round %d caller %d: %q %v (first %q)", round, i, paths[i], errs[i], paths[0])
			}
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			t.Fatal(err)
		}
		mf, err := modfile.Parse(paths[0], data, nil)
		if err != nil || len(mf.Replace) != 1 {
			t.Fatalf("round %d: the go.mod does not parse: %v\n%s", round, err, data)
		}
		host := mf.Replace[0].New.Path
		if _, err := os.Stat(filepath.Join(host, "web", "fetch")); err != nil {
			t.Errorf("round %d: the host module's web link: %v", round, err)
		}
		leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(paths[0]), "go.mod.*"))
		links, _ := filepath.Glob(filepath.Join(host, "web.*"))
		if len(leftovers)+len(links) != 0 {
			t.Errorf("round %d: temporary files left: %v %v", round, leftovers, links)
		}
	}
}

// GOWORK comes from the go command's environment (env) when it has one: a client of the
// language server can run with another than the server's.
func TestRetryEnv(t *testing.T) {
	t.Setenv("GOWORK", "")
	t.Setenv("MARMOT_GOCACHE", filepath.Join(t.TempDir(), "gocache"))
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "web", "fetch"), 0o755)
	ws := t.TempDir()
	mod := filepath.Join(ws, "m")
	_ = os.MkdirAll(mod, 0o755)
	_ = os.WriteFile(filepath.Join(mod, "go.mod"), []byte("module example.com/m\n\ngo 1.24\n"), 0o644)
	_ = os.WriteFile(filepath.Join(ws, "go.work"), []byte("go 1.24\n\nuse ./m\n"), 0o644)
	missing := "no required module provides package " + Module + "/web/fetch"
	if f := Retry(mod, root, nil, missing); f != "" {
		t.Errorf("a workspace: %s", f)
	}
	if f := Retry(mod, root, []string{"GOWORK=off"}, missing); f == "" {
		t.Error("GOWORK=off in env: no -modfile")
	}
}
