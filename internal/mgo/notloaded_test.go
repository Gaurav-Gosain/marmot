package mgo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A .mgo file that the type pass does not load gets CodeNotLoaded and no
// output: before, Gen wrote it with its array operators as written. The
// same file lowers when the context of the type pass selects it.
func TestNotLoaded(t *testing.T) {
	dir := t.TempDir()
	src := "//go:build mgotest_web\n\npackage main\n\nfunc main() {\n\ta := [2]float32{1, 2}\n\tb := a + a\n\tprintln(b[0])\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/x\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "main.mgo")
	files := []File{{Name: name, Src: []byte(src)}}
	host := Context{GOOS: "linux", GOARCH: "amd64"}
	web := Context{GOOS: "linux", GOARCH: "amd64", Tags: []string{"mgotest_web"}}
	if host.Includes(files[0]) || !web.Includes(files[0]) {
		t.Fatalf("Includes: %v without the tag, %v with it; want false, true", host.Includes(files[0]), web.Includes(files[0]))
	}
	outs, err := Gen(files, PackagesArity(dir, host.Env(os.Environ(), ""), files))
	el, ok := err.(ErrorList)
	if !ok || len(el) != 1 || el[0].Code != CodeNotLoaded || !strings.Contains(el[0].Msg, "mgotest_web") || len(outs) != 0 {
		t.Fatalf("Gen without the tag: %d outputs, error %v; want no output and one %s naming the constraint", len(outs), err, CodeNotLoaded)
	}
	outs, err = Gen(files, PackagesArity(dir, web.Env(os.Environ(), ""), files))
	if err != nil || len(outs) != 1 || strings.Contains(string(outs[0].Src), "a + a") {
		t.Fatalf("Gen with the tag: error %v, outputs %d; want the + lowered", err, len(outs))
	}
}
