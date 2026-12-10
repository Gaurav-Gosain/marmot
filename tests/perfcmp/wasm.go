package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// -target wasip1/wasm builds the programs for WASI preview 1 and runs each
// under node with tests/wasm/run.mjs (the plain WASI host of the tests), so
// wall, CPU and peak RSS are node's: its startup is in every sample of both
// sides. sketch and tuios are left out (they read files and a terminal).
var (
	flTarget = flag.String("target", "", "build target: empty for native, or wasip1/wasm (run under node with tests/wasm/run.mjs)")
	flNode   = flag.String("node", "node", "-target wasip1/wasm: the node binary")
)

const wasmTarget = "wasip1/wasm"

// wasmRunner is the absolute path of tests/wasm/run.mjs; nodeBin is the node
// binary, both set by setupTarget.
var wasmRunner, nodeBin string

func wasmMode() bool { return *flTarget == wasmTarget }

// setupTarget checks -target and, for wasm, finds node and the runner and
// prints them with node's version.
func setupTarget(repo string) error {
	switch *flTarget {
	case "":
		return nil
	case wasmTarget:
	default:
		return fmt.Errorf("-target %q: only %s is supported", *flTarget, wasmTarget)
	}
	n, err := exec.LookPath(*flNode)
	if err != nil {
		return fmt.Errorf("-target %s needs node: %v", wasmTarget, err)
	}
	if nodeBin, err = filepath.Abs(n); err != nil {
		return err
	}
	wasmRunner = filepath.Join(repo, "tests", "wasm", "run.mjs")
	if _, err := os.Stat(wasmRunner); err != nil {
		return fmt.Errorf("-target %s needs %s: %v", wasmTarget, wasmRunner, err)
	}
	v, err := exec.Command(nodeBin, "--version").Output()
	if err != nil {
		return fmt.Errorf("%s --version: %v", nodeBin, err)
	}
	fmt.Printf("target: %s, run by node %s (%s) with %s\n", wasmTarget, strings.TrimSpace(string(v)), nodeBin, wasmRunner)
	return nil
}

// targetBuildArgs is what -target adds to marmot build.
func targetBuildArgs() []string {
	if *flTarget == "" {
		return nil
	}
	return []string{"-target", *flTarget}
}

// binSuffix is the file suffix of a built program.
func binSuffix() string {
	if wasmMode() {
		return ".wasm"
	}
	return ""
}

// progArgv is the command line that runs the built program bin with p's
// arguments: the binary itself, or node with the runner for wasm. An
// argument "@name" names a file perfcmp made next to the binaries.
func progArgv(p program, bin string) (string, []string) {
	args := slices.Clone(p.args)
	for i, a := range args {
		if strings.HasPrefix(a, "@") {
			args[i] = filepath.Join(filepath.Dir(bin), a[1:])
		}
	}
	if wasmMode() {
		return nodeBin, append([]string{wasmRunner, bin}, args...)
	}
	return bin, args
}

// wasmProgram reports whether p runs under -target wasip1/wasm.
func wasmProgram(p program) bool { return p.name != "sketch" && p.name != "tuios" }
