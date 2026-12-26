package main

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
)

func TestFixJSONProgress(t *testing.T) {
	for _, later := range []bool{true, false} {
		var out bytes.Buffer
		rep := &diag.Reporter{W: &out, Dir: t.TempDir(), Command: "fix", Start: time.Now()}
		rep.Mode = diag.ModeJSON
		done := []diag.Applied{{File: "first.go", Title: "add comma", Line: 2}}
		last := []diag.Diagnostic{{Severity: diag.Error, Message: "unused import"}}
		var err error
		if later {
			err = &diag.FixError{File: "next.go", Reason: "stale"}
		}
		if code := reportFix(rep, done, last, err, true); code != 1 {
			t.Fatalf("exit %d", code)
		}
		dec := json.NewDecoder(&out)
		var kinds []string
		var record struct {
			Kind, File string
			ExitCode   int
		}
		for dec.More() {
			if err := dec.Decode(&record); err != nil {
				t.Fatal(err)
			}
			kinds = append(kinds, record.Kind)
			if record.Kind == "fix" && record.File != "first.go" {
				t.Errorf("wrong fix %q", record.File)
			}
		}
		if len(kinds) != 3 || kinds[0] != "fix" || kinds[1] != "diagnostic" || kinds[2] != "result" || record.ExitCode != 1 {
			t.Errorf("late failure %v: records %v, exitCode %d", later, kinds, record.ExitCode)
		}
	}
}

func TestFixJSONUsage(t *testing.T) {
	t.Setenv("MARMOT_OUTPUT", "plain")
	var out bytes.Buffer
	old := errOut
	defer func() { errOut = old }()
	errOut = &out
	if code := cmdFix([]string{"-json", "-unknown"}); code != 2 || !bytes.Contains(out.Bytes(), []byte(`"exitCode":2`)) {
		t.Errorf("exit %d, output %s", code, out.String())
	}
}
