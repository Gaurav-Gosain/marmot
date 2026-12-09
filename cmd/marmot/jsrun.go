package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/Gaurav-Gosain/marmot/internal/driver"
)

// programCmd is the command that runs the program exe that a build for
// target (as -target names it, "" for GOOS and GOARCH or the host) wrote. A
// js/wasm program runs under Node with lib/wasm/wasm_exec_node.js of root, as
// go_js_wasm_exec runs gc's. Every other program runs directly.
func programCmd(target, root, exe string, args []string) (*exec.Cmd, error) {
	if !driver.IsJSTarget(driver.ResolveTarget(target)) {
		return exec.Command(exe, args...), nil
	}
	node := os.Getenv("NODE")
	if node == "" {
		node = "node"
	}
	path, err := exec.LookPath(node)
	if err != nil {
		return nil, fmt.Errorf("a js/wasm program runs under Node.js, and %s is not found: install Node.js, or set NODE to its path", node)
	}
	runner := filepath.Join(root, "lib", "wasm", "wasm_exec_node.js")
	if _, err := os.Stat(runner); err != nil {
		return nil, fmt.Errorf("a js/wasm program runs with %s: %v", runner, err)
	}
	return exec.Command(path, append([]string{runner, exe}, args...)...), nil
}
