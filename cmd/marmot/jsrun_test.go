package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// TestProgramCmd checks how marmot run and marmot test start a program: a
// js/wasm one (from -target or GOOS and GOARCH) under Node with
// lib/wasm/wasm_exec_node.js, any other one directly.
func TestProgramCmd(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	root := t.TempDir()
	runner := filepath.Join(root, "lib", "wasm", "wasm_exec_node.js")
	if err := os.MkdirAll(filepath.Dir(runner), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runner, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NODE", sh)
	t.Setenv("GOOS", "")
	t.Setenv("GOARCH", "")
	cmd, err := programCmd("js/wasm", root, "p.wasm", []string{"-test.v"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{sh, runner, "p.wasm", "-test.v"}; !slices.Equal(cmd.Args, want) || cmd.Path != sh {
		t.Errorf("js/wasm: %s %v, want %v", cmd.Path, cmd.Args, want)
	}
	cmd, err = programCmd("", root, "p.test", []string{"-test.v"})
	if err != nil || cmd.Args[0] != "p.test" || len(cmd.Args) != 2 {
		t.Errorf("host: %v, %v", cmd.Args, err)
	}
	t.Setenv("GOOS", "js")
	t.Setenv("GOARCH", "wasm")
	if cmd, err = programCmd("", root, "p.wasm", nil); err != nil || cmd.Path != sh {
		t.Errorf("GOOS=js GOARCH=wasm: %v, %v", cmd.Args, err)
	}
	t.Setenv("NODE", filepath.Join(root, "no-node"))
	if _, err := programCmd("js/wasm", root, "p.wasm", nil); err == nil {
		t.Error("no error without Node")
	}
}
