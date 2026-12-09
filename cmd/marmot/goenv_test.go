package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// marmot env answers MARMOT_ROOT and MARMOT_WASM_EXEC itself, in the order
// asked and mixed with go env's variables, plain and with -json.
func TestEnvOwnVars(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MARMOT_ROOT", root)
	exec := filepath.Join(root, "lib", "wasm", "wasm_exec.js")
	env := func(args ...string) string {
		t.Helper()
		var out, errs strings.Builder
		if c := envTo(&out, &errs, args); c != 0 {
			t.Fatalf("marmot env %v: exit %d\n%s", args, c, errs.String())
		}
		return out.String()
	}
	if got, want := env("MARMOT_WASM_EXEC", "MARMOT_ROOT"), exec+"\n"+root+"\n"; got != want {
		t.Errorf("marmot env MARMOT_WASM_EXEC MARMOT_ROOT = %q, want %q", got, want)
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(env("-json", "MARMOT_WASM_EXEC")), &m); err != nil || len(m) != 1 || m["MARMOT_WASM_EXEC"] != exec {
		t.Errorf("marmot env -json MARMOT_WASM_EXEC = %v (%v)", m, err)
	}
	if _, err := gcGo(); err != nil {
		t.Skip("no go command:", err)
	}
	t.Setenv("GOOS", "js")
	t.Setenv("GOARCH", "wasm")
	if got, want := env("GOOS", "MARMOT_WASM_EXEC", "GOARCH"), "js\n"+exec+"\nwasm\n"; got != want {
		t.Errorf("marmot env GOOS MARMOT_WASM_EXEC GOARCH = %q, want %q", got, want)
	}
	m = nil
	if err := json.Unmarshal([]byte(env("-json", "GOOS", "MARMOT_ROOT")), &m); err != nil || m["GOOS"] != "js" || m["MARMOT_ROOT"] != root || len(m) != 2 {
		t.Errorf("marmot env -json GOOS MARMOT_ROOT = %v (%v)", m, err)
	}
}

// The wasm_exec.js that marmot env MARMOT_WASM_EXEC names is in the
// repository, so a root (a checkout or a release, which copies lib/) has
// it, and it defines the class that Go's pages construct.
func TestWasmExecShipped(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"globalThis.Go = class", "marmot_js_start", "marmot_js_tick", "_scheduledTimeouts"} {
		if !strings.Contains(string(b), s) {
			t.Errorf("lib/wasm/wasm_exec.js has no %q", s)
		}
	}
	if _, err := exec.LookPath("node"); err == nil {
		if out, err := exec.Command("node", "--check", filepath.Join("..", "..", "lib", "wasm", "wasm_exec.js")).CombinedOutput(); err != nil {
			t.Errorf("node --check lib/wasm/wasm_exec.js: %v\n%s", err, out)
		}
	}
}
