package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/driver"
)

// ownEnv are the variables that marmot env answers itself. go env answers
// the others.
var ownEnv = map[string]func() (string, error){
	// MARMOT_ROOT: the directory that holds lib/src and build/bin.
	"MARMOT_ROOT": driver.FindRoot,
	// MARMOT_WASM_EXEC: the wasm_exec.js that a page loads with a js/wasm
	// program that marmot built, in place of $(go env GOROOT)/lib/wasm/wasm_exec.js.
	"MARMOT_WASM_EXEC": func() (string, error) {
		r, err := driver.FindRoot()
		if err != nil {
			return "", err
		}
		return filepath.Join(r, "lib", "wasm", "wasm_exec.js"), nil
	},
}

// cmdEnv implements marmot env: go env with the same arguments, except
// that marmot prints its own variables (ownEnv) itself. A call that names
// none of them goes to go env unchanged.
func cmdEnv(args []string) int {
	return envTo(os.Stdout, os.Stderr, args)
}

func envTo(stdout, stderr io.Writer, args []string) int {
	var names, goNames []string
	asJSON, own := false, false
	for _, a := range args {
		switch {
		case a == "-json" || a == "--json":
			asJSON = true
		case strings.HasPrefix(a, "-"):
			// -w, -u and the rest change or list go's settings: go env's.
			return forwardGo(append([]string{"env"}, args...))
		default:
			names = append(names, a)
			if _, ok := ownEnv[a]; ok {
				own = true
			} else {
				goNames = append(goNames, a)
			}
		}
	}
	if !own {
		return forwardGo(append([]string{"env"}, args...))
	}
	vals := map[string]string{}
	if len(goNames) > 0 {
		g, err := gcGo()
		if err != nil {
			fmt.Fprintln(stderr, "marmot:", err)
			return 1
		}
		goArgs := []string{"env"}
		if asJSON {
			goArgs = append(goArgs, "-json")
		}
		cmd := exec.Command(g, append(goArgs, goNames...)...)
		cmd.Stderr = stderr
		out, err := cmd.Output()
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			return max(ee.ExitCode(), 1)
		}
		if err != nil {
			fmt.Fprintln(stderr, "marmot:", err)
			return 1
		}
		if asJSON {
			if err := json.Unmarshal(out, &vals); err != nil {
				fmt.Fprintln(stderr, "marmot: go env -json:", err)
				return 1
			}
		} else {
			lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
			if len(lines) != len(goNames) {
				fmt.Fprintf(stderr, "marmot: go env printed %d lines for %d variables\n", len(lines), len(goNames))
				return 1
			}
			for i, n := range goNames {
				vals[n] = lines[i]
			}
		}
	}
	for _, n := range names {
		if f, ok := ownEnv[n]; ok {
			v, err := f()
			if err != nil {
				fmt.Fprintln(stderr, "marmot:", err)
				return 1
			}
			vals[n] = v
		}
	}
	if asJSON {
		// go env -json's form: sorted keys, tab indent.
		b, _ := json.MarshalIndent(vals, "", "\t")
		fmt.Fprintf(stdout, "%s\n", b)
		return 0
	}
	for _, n := range names {
		fmt.Fprintln(stdout, vals[n])
	}
	return 0
}
