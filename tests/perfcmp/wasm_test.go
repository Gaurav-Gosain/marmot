package main

import (
	"path/filepath"
	"slices"
	"testing"
)

// setTarget sets -target for one test.
func setTarget(t *testing.T, target string) {
	old, oldNode, oldRunner := *flTarget, nodeBin, wasmRunner
	*flTarget = target
	t.Cleanup(func() { *flTarget, nodeBin, wasmRunner = old, oldNode, oldRunner })
}

func TestTargetNative(t *testing.T) {
	setTarget(t, "")
	if a := targetBuildArgs(); a != nil {
		t.Errorf("targetBuildArgs = %q, want none", a)
	}
	if s := binSuffix(); s != "" {
		t.Errorf("binSuffix = %q", s)
	}
	p := program{name: "sketch", args: []string{"@sketch.md", "-f", "svg"}}
	name, args := progArgv(p, "/w/sketch-dev-A")
	if name != "/w/sketch-dev-A" || !slices.Equal(args, []string{"/w/sketch.md", "-f", "svg"}) {
		t.Errorf("progArgv = %q %q", name, args)
	}
}

func TestTargetWasm(t *testing.T) {
	setTarget(t, wasmTarget)
	nodeBin, wasmRunner = "/usr/bin/node", "/r/tests/wasm/run.mjs"
	if a := targetBuildArgs(); !slices.Equal(a, []string{"-target", "wasip1/wasm"}) {
		t.Errorf("targetBuildArgs = %q", a)
	}
	if s := binSuffix(); s != ".wasm" {
		t.Errorf("binSuffix = %q", s)
	}
	p := program{name: "nbody", args: []string{"@in.txt", "5"}}
	name, args := progArgv(p, "/w/nbody-dev-A.wasm")
	want := []string{"/r/tests/wasm/run.mjs", "/w/nbody-dev-A.wasm", "/w/in.txt", "5"}
	if name != "/usr/bin/node" || !slices.Equal(args, want) {
		t.Errorf("progArgv = %q %q, want /usr/bin/node %q", name, args, want)
	}
	if wasmProgram(program{name: "tuios"}) || wasmProgram(program{name: "sketch"}) || !wasmProgram(p) {
		t.Error("wasmProgram: tuios and sketch must be left out, bench programs kept")
	}
}

func TestTargetBad(t *testing.T) {
	setTarget(t, "js/wasm")
	if err := setupTarget(t.TempDir()); err == nil {
		t.Error("setupTarget accepted -target js/wasm")
	}
}

func TestTargetNoRunner(t *testing.T) {
	setTarget(t, wasmTarget)
	old := *flNode
	*flNode = "sh" // any binary on PATH: the missing runner must fail first
	t.Cleanup(func() { *flNode = old })
	dir := t.TempDir()
	if err := setupTarget(dir); err == nil {
		t.Errorf("setupTarget accepted a tree without %s", filepath.Join(dir, "tests", "wasm", "run.mjs"))
	}
}
