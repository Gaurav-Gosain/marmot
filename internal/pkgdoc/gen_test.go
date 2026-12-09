package pkgdoc

import (
	"os"
	"strings"
	"testing"
)

// TestGenerateLocal writes a site for the packages in PKGDOC_PKGS to
// PKGDOC_OUT. It is a development aid and skips without them.
func TestGenerateLocal(t *testing.T) {
	out, pkgs := os.Getenv("PKGDOC_OUT"), os.Getenv("PKGDOC_PKGS")
	if out == "" || pkgs == "" {
		t.Skip("set PKGDOC_OUT and PKGDOC_PKGS")
	}
	ps, err := Load(LoadConfig{Patterns: strings.Fields(pkgs), Log: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{Out: out, Title: "Go packages", GoVersion: os.Getenv("PKGDOC_GOVERSION")}
	if d := os.Getenv("PKGDOC_THEME"); d != "" {
		opt.Theme = os.DirFS(d)
	}
	if err := Generate(ps, opt); err != nil {
		t.Fatal(err)
	}
	bad, err := CheckLinks(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Error("broken link:", b)
	}
}
