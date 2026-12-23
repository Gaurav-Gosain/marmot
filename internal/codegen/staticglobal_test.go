package codegen

import "testing"

// main writes X only after p.init has copied X into Y. Require the strict
// checker to accept the actual fold, rather than silently skipping the load.
func TestStaticLoadBeforeMainStore(t *testing.T) {
	if !optMapLitAll {
		t.Skip("static loads disabled")
	}
	t.Setenv("MARMOT_PASSCHECK", "escape")
	t.Setenv("MARMOT_PASSCHECK_STRICT", "1")
	prog, pkgs, files := buildSourceProgram(t, []struct{ path, src string }{
		{"runtime", "package runtime"},
		{"p", "package p\nvar X = 1\nvar Y = X"},
		{"main", `package main
import "p"
func main() { p.X = 2; println(p.X, p.Y) }`},
	})
	p, err := NewProgram(prog, pkgs, files, Options{GOOS: "linux", GOARCH: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	m := p.newModule(pkgs[1])
	m.static = m.analyzeStaticInit(pkgs[1])
	m.static.checkLoads()
	if n := m.vc.StaticLoad.Load(); n != 1 {
		t.Fatalf("checked %d static loads, want 1", n)
	}
	if len(m.errs) != 0 || len(m.fb) != 0 {
		t.Fatalf("rejected the load of p.X: %v %v", m.errs, m.fb)
	}
}
