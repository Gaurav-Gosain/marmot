package mgo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The type pass runs with -modfile in GOFLAGS, as the host module of a
// build or of marmot gen sets it. Bug class: a flag that go/packages
// rejects in GOFLAGS (it asks the go command its version with
// GO111MODULE=off) fails every type pass of such a module.
func TestTypePassModfile(t *testing.T) {
	dir := t.TempDir()
	mod := "module example.com/m\n\ngo 1.24\n"
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644)
	alt := filepath.Join(t.TempDir(), "alt.mod")
	os.WriteFile(alt, []byte(mod), 0o644)
	src := []byte("package main\n\nimport \"fmt\"\n\nfunc main() {\n\ta := [2]int{1, 2}\n\tfmt.Println(a + a)\n}\n")
	files := []File{{Name: filepath.Join(dir, "main.mgo"), Src: src}}
	env := append(goEnv(), "GOFLAGS=-modfile="+alt)
	outs, err := Gen(files, PackagesArity(dir, env, files))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(outs[0].Src); !strings.Contains(got, "[2]int{a[0] + a[0], a[1] + a[1]}") {
		t.Fatalf("a + a is not lowered:\n%s", got)
	}
}

func TestModfileFlag(t *testing.T) {
	env, flags := modfileFlag([]string{"GOFLAGS=-x", "HOME=/h", "GOFLAGS=-tags=a -modfile=/m.mod -mod=mod"})
	if strings.Join(flags, " ") != "-modfile=/m.mod" || env[2] != "GOFLAGS=-tags=a -mod=mod" || env[0] != "GOFLAGS=-x" {
		t.Fatalf("env %q, flags %q", env, flags)
	}
	if env, flags := modfileFlag([]string{"GOFLAGS=-tags=a"}); flags != nil || env[0] != "GOFLAGS=-tags=a" {
		t.Fatalf("env %q, flags %q", env, flags)
	}
}
