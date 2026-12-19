package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRunFile: a run file is gzipped JSON named DATE-CPUSLUG.json.gz. The root, the home
// directory, the host name and the user name in errors and notes are replaced, so the file
// passes privateStrings. The machine records keep their data.
func TestRunFile(t *testing.T) {
	const root, home, host, user = "/home/alice/src/marmot", "/home/alice", "benchhost", "alice"
	m := Machine{Governors: map[string]int{"performance": 4}, Cmdline: map[string]string{"mitigations": "off"}}
	f := File{
		Meta: Meta{Date: "2026-12-19", CPU: "AMD Ryzen 9 7950X 16-Core Processor", Notes: "run on benchhost by alice", MachineStart: &m},
		Results: []Result{
			{Program: "fib", Toolchain: "go", Status: "ok", Run: &Stat{Median: 10}},
			{Program: "dot", Toolchain: "marmot-release", Status: "build_failed", Error: root + "/bench/programs/dot/main.go:3: undefined: x; cache " + home + "/.cache/marmot"},
		},
	}
	dir := t.TempDir()
	path, err := writeRunFile(dir, f, root, home, host, user)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "2026-12-19-amd-ryzen-9-7950x-16-core-processor.json.gz"); path != want {
		t.Errorf("path %s, want %s", path, want)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if err := privateStrings(data, host, user); err != nil {
		t.Errorf("the run file fails privateStrings: %v\n%s", err, data)
	}
	var back File
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if e := back.Results[1].Error; !strings.HasPrefix(e, "ROOT/bench/programs/dot/main.go:3:") || !strings.Contains(e, "HOME/.cache/marmot") {
		t.Errorf("error after scrub: %q", e)
	}
	if back.Meta.Notes != "run on HOST by USER" {
		t.Errorf("notes after scrub: %q", back.Meta.Notes)
	}
	if back.Meta.MachineStart == nil || back.Meta.MachineStart.Governors["performance"] != 4 {
		t.Errorf("machine record lost: %+v", back.Meta.MachineStart)
	}
}

// TestRunFileRefuses: a private string that scrub cannot replace stops the write.
func TestRunFileRefuses(t *testing.T) {
	f := File{Meta: Meta{Date: "2026-12-19", CPU: "x86", Notes: "copied from /Users/bob/bench"}}
	dir := t.TempDir()
	if _, err := writeRunFile(dir, f, "/src/marmot", "/home/alice", "benchhost", "alice"); err == nil {
		t.Error("writeRunFile wrote a file with another home path")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "*")); len(m) != 0 {
		t.Errorf("files written: %v", m)
	}
}

func TestCPUSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Apple M3 Max":                           "apple-m3-max",
		"Intel(R) Core(TM) i9-13900K":            "intel-r-core-tm-i9-13900k",
		"":                                       "unknown-cpu",
		strings.Repeat("very long cpu name ", 5): "very-long-cpu-name-very-long-cpu-name-very-long",
	} {
		if got := cpuSlug(in); got != want {
			t.Errorf("cpuSlug(%q) = %q, want %q", in, got, want)
		}
	}
}
