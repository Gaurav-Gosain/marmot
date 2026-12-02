package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// marmotEnvFile, in the main module's root (the directory of go.mod, from
// the current directory up), sets MARMOT_* variables that the environment
// does not set: one MARMOT_NAME=VALUE per line, # starts a comment line.
// Tools that run marmot with a cleared environment (Turbopack clears it for
// TURBOPACK_GO) then still build with the module's settings, for example
// MARMOT_RELEASE=1. The environment wins over the file.
const marmotEnvFile = "marmot.env"

// envSetting is one line of marmot.env.
type envSetting struct {
	Key, Value, File string
	Line             int
	Set              bool // false: the environment sets Key, so the line is not used
}

// marmotEnv holds the settings loadMarmotEnv read, for -x and marmot doctor.
var marmotEnv []envSetting

// loadMarmotEnv applies marmot.env of the module around dir. A line that is
// not MARMOT_NAME=VALUE is reported on stderr and not used.
func loadMarmotEnv(dir string, stderr io.Writer) {
	root := moduleRoot(dir)
	if root == "" {
		return
	}
	file := filepath.Join(root, marmotEnvFile)
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || !strings.HasPrefix(k, "MARMOT_") || len(k) == len("MARMOT_") || strings.ContainsAny(k, " \t") {
			fmt.Fprintf(stderr, "marmot: %s:%d: marmot.env reads only MARMOT_NAME=VALUE lines. This line is not used.\n", file, i+1)
			continue
		}
		s := envSetting{Key: k, Value: v, File: file, Line: i + 1}
		if _, inEnv := os.LookupEnv(k); !inEnv {
			s.Set = os.Setenv(k, v) == nil
		}
		marmotEnv = append(marmotEnv, s)
	}
}

// moduleRoot is the nearest directory at or above dir with a go.mod, "" when
// there is none.
func moduleRoot(dir string) string {
	for d := dir; ; {
		if fi, err := os.Stat(filepath.Join(d, "go.mod")); err == nil && fi.Mode().IsRegular() {
			return d
		}
		p := filepath.Dir(d)
		if p == d {
			return ""
		}
		d = p
	}
}

// marmotEnvLines describes each marmot.env setting: what it set, or that the
// environment overrides it.
func marmotEnvLines() []string {
	var out []string
	for _, s := range marmotEnv {
		if s.Set {
			out = append(out, fmt.Sprintf("%s:%d sets %s=%s", s.File, s.Line, s.Key, s.Value))
		} else {
			out = append(out, fmt.Sprintf("%s:%d: %s is not used: the environment sets %s=%s", s.File, s.Line, s.Key, s.Key, os.Getenv(s.Key)))
		}
	}
	return out
}

// printMarmotEnv writes marmotEnvLines for -x.
func printMarmotEnv(w io.Writer) {
	for _, l := range marmotEnvLines() {
		fmt.Fprintln(w, "marmot: "+l)
	}
}
