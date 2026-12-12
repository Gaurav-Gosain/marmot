package diag

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// ParseTestOutput takes the status of every test from the framing of
// -test.v=test2json, as gc's test2json does. The tests of
// testdata/framing write output that looks like framing: output with no
// newline before the next frame, and lines that read like a result or the
// start of a test. Their statuses must equal those of go test -json.
func TestFramingMatchesTest2JSON(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a test binary with go")
	}
	goCmd, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	dir, err := filepath.Abs(filepath.Join("testdata", "framing"))
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
	bin := filepath.Join(t.TempDir(), "framing.test")
	build := exec.Command(goCmd, "test", "-c", "-o", bin, ".")
	build.Dir, build.Env = dir, env
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go test -c: %v\n%s", err, out)
	}

	// gc: go test -json.
	want := map[string]string{}
	gj := exec.Command(goCmd, "test", "-json", "-count=1", ".")
	gj.Dir, gj.Env = dir, env
	out, _ := gj.Output() // the package fails on purpose
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var ev struct{ Action, Test string }
		if err := dec.Decode(&ev); err != nil {
			t.Fatalf("go test -json: %v", err)
		}
		if ev.Test != "" && (ev.Action == "pass" || ev.Action == "fail" || ev.Action == "skip") {
			want[ev.Test] = ev.Action
		}
	}
	if len(want) == 0 {
		t.Fatalf("go test -json reported no tests:\n%s", out)
	}

	// marmot: the binary with -test.v=test2json, parsed.
	run := exec.Command(bin, "-test.v=test2json")
	run.Dir = dir
	raw, _ := run.CombinedOutput()
	got := map[string]string{}
	for _, r := range ParseTestOutput(bytes.NewReader(raw), "example.com/framing", dir, nil) {
		got[r.Name] = r.Status
	}
	if !maps.Equal(got, want) {
		t.Errorf("statuses differ from go test -json\ngot  %v\nwant %v\noutput:\n%q", got, want, raw)
	}
	// The failure location comes from the error text (^O ... ^N), also
	// after output with no newline.
	for _, r := range ParseTestOutput(bytes.NewReader(raw), "example.com/framing", dir, nil) {
		if r.Name == "TestSub/bad" && (r.Line != 27 || r.Message != "bad") {
			t.Errorf("TestSub/bad: location %s:%d %q, want framing_test.go:27 \"bad\"", r.File, r.Line, r.Message)
		}
	}
}
