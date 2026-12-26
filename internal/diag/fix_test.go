package diag

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

const fixInput = "package p\nvar café = 1\n"

func writeFixInput(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
}

func checkFixFiles(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(want) {
		t.Errorf("unexpected files in %s: %v", dir, entries)
	}
	for name, text := range want {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(data) != text {
			t.Errorf("%s contains %q, want %q (read error %v)", name, data, text, err)
		}
	}
}

func fixEdit(path string, start, end int, text string) Edit {
	sp := Span{File: path, Line: 2, Col: start, EndLine: 2, EndCol: end}
	return Edit{File: path, Span: sp, NewText: text}
}

func fixDiagnostic(edits ...Edit) Diagnostic {
	return Diagnostic{Span: edits[0].Span, Fixes: []Fix{{Applicability: MachineApplicable, Edits: edits}}}
}

func rejectFix(t *testing.T, ds []Diagnostic, path, reason string) {
	t.Helper()
	applied, err := ApplyFixes(ds, nil, false)
	if err == nil || len(applied) != 0 {
		t.Errorf("expected rejection, got %v, %v", applied, err)
		return
	}
	// cmdFix uses Reporter.Fail on an ApplyFixes error.
	var out bytes.Buffer
	r := Reporter{Settings: Settings{Mode: ModeJSON}, W: &out, Command: "fix"}
	if r.Fail(err) != 1 {
		t.Fatal("expected exit 1")
	}
	lines := bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n"))
	var result struct {
		Kind, Command            string
		OK                       bool
		Schema, Errors, ExitCode int
		FixError                 struct{ File, Reason string }
	}
	if json.Unmarshal(lines[len(lines)-1], &result) != nil || result.Kind != "result" || result.Command != "fix" ||
		result.Schema != 1 || result.OK || result.Errors != 1 || result.ExitCode != 1 ||
		result.FixError.File != path || result.FixError.Reason != reason {
		t.Errorf("expected a %s result for %s, got %s", reason, path, out.String())
	}
}

func TestFixMultibyte(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	writeFixInput(t, path, fixInput)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	ds := Finish([]Diagnostic{fixDiagnostic(fixEdit(path, 8, 10, "è"), fixEdit(path, 13, 14, "22"))}, NewSources(), Options{})
	if applied, err := ApplyFixes(ds, nil, false); err != nil || len(applied) != 1 {
		t.Fatalf("applied %v, error %v", applied, err)
	}
	checkFixFiles(t, dir, map[string]string{"a.go": "package p\nvar cafè = 22\n"})
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(before, after) || before.Mode() != after.Mode() {
		t.Errorf("expected replacement with mode %v, got %v", before.Mode(), after.Mode())
	}
}

func TestFixChangedSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	const original = "package p\nfunc f() { x := 1; x := 2 }\n"
	writeFixInput(t, path, original)
	ds := Process("a.go:2:22: no new variables on left side of :=", NewSources(), Options{Dir: dir})
	if len(ds) != 1 || len(ds[0].Fixes) != 1 {
		t.Fatalf("expected a suggested fix: %+v", ds)
	}
	// Same size, same text at the edit, different content elsewhere.
	changed := strings.Replace(original, "1", "9", 1)
	writeFixInput(t, path, changed)
	rejectFix(t, ds, path, "stale")
	checkFixFiles(t, dir, map[string]string{"a.go": changed})
}

func TestFixDeletedSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	writeFixInput(t, path, fixInput)
	ds := Finish([]Diagnostic{fixDiagnostic(fixEdit(path, 5, 10, "name"))}, NewSources(), Options{})
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	rejectFix(t, ds, path, "stale")
	checkFixFiles(t, dir, nil)
}

func TestFixConflicts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	replace := fixEdit(path, 5, 10, "name")
	insert := fixEdit(path, 5, 5, "prefix")
	for _, tc := range []struct {
		name, reason string
		ds           []Diagnostic
	}{
		{"within one fix", "overlap", []Diagnostic{fixDiagnostic(replace, fixEdit(path, 7, 10, "x"))}},
		{"between fixes", "overlap", []Diagnostic{fixDiagnostic(replace), fixDiagnostic(replace)}},
		{"insert twice", "overlap", []Diagnostic{fixDiagnostic(insert, insert)}},
		{"insert first", "overlap", []Diagnostic{fixDiagnostic(insert), fixDiagnostic(replace)}},
		{"insert inside", "overlap", []Diagnostic{fixDiagnostic(replace, fixEdit(path, 6, 6, "x"))}},
		{"split rune", "invalid", []Diagnostic{fixDiagnostic(fixEdit(path, 8, 9, "x"))}},
		{"past line", "invalid", []Diagnostic{fixDiagnostic(fixEdit(path, 5, 42, "x"))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFixInput(t, path, fixInput)
			rejectFix(t, Finish(tc.ds, NewSources(), Options{}), path, tc.reason)
			checkFixFiles(t, dir, map[string]string{"a.go": fixInput})
		})
	}
}

func TestFixSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	writeFixInput(t, filepath.Join(dir, "target.go"), fixInput)
	if err := os.Symlink("target.go", path); err != nil {
		t.Fatal(err)
	}
	ds := Finish([]Diagnostic{fixDiagnostic(fixEdit(path, 5, 10, "name"))}, NewSources(), Options{})
	rejectFix(t, ds, path, "symlink")
	if dest, err := os.Readlink(path); err != nil || dest != "target.go" {
		t.Errorf("link changed: %q, %v", dest, err)
	}
	checkFixFiles(t, dir, map[string]string{"a.go": fixInput, "target.go": fixInput})
}

func TestFixReadOnlyFolder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	writeFixInput(t, path, fixInput)
	ds := Finish([]Diagnostic{fixDiagnostic(fixEdit(path, 5, 10, "name"))}, NewSources(), Options{})
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	if os.Geteuid() == 0 {
		t.Skip("root can write in a read-only folder")
	}
	if applied, err := ApplyFixes(ds, nil, false); !errors.Is(err, os.ErrPermission) || len(applied) != 0 {
		t.Errorf("expected permission error, got %v, %v", applied, err)
	}
	checkFixFiles(t, dir, map[string]string{"a.go": fixInput})
}

func TestFixSecondFileChanged(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	writeFixInput(t, a, fixInput)
	writeFixInput(t, b, fixInput)
	ds := Finish([]Diagnostic{fixDiagnostic(fixEdit(a, 5, 10, "name"), fixEdit(b, 5, 10, "name"))}, NewSources(), Options{})
	changed := fixInput + "// changed\n"
	writeFixInput(t, b, changed)
	rejectFix(t, ds, b, "stale")
	checkFixFiles(t, dir, map[string]string{"a.go": fixInput, "b.go": changed})
}

// Limit only the child process. Its second file exceeds the size limit
// after a partial write. The first file fits.
func TestFixFailedWrite(t *testing.T) {
	if dir := os.Getenv("DIAG_LIMIT_FIX"); dir != "" {
		a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
		ds := Finish([]Diagnostic{fixDiagnostic(fixEdit(a, 5, 10, "name")), fixDiagnostic(fixEdit(b, 5, 10, strings.Repeat("x", 8192)))}, NewSources(), Options{})
		if applied, err := ApplyFixes(ds, nil, false); !errors.Is(err, syscall.EFBIG) || len(applied) != 0 {
			t.Fatalf("expected write failure, got %v, %v", applied, err)
		}
		return
	}
	dir := t.TempDir()
	writeFixInput(t, filepath.Join(dir, "a.go"), fixInput)
	writeFixInput(t, filepath.Join(dir, "b.go"), fixInput)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", `ulimit -f 1 && trap '' XFSZ && exec "$1" -test.run='^TestFixFailedWrite$'`, "sh", exe)
	cmd.Env = append(os.Environ(), "DIAG_LIMIT_FIX="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("limited child: %v: %s", err, out)
	}
	checkFixFiles(t, dir, map[string]string{"a.go": fixInput, "b.go": fixInput})
}

// Fail after all writes have succeeded, once by changing the source
// and once by removing the file that the second rename needs.
func TestFixRollback(t *testing.T) {
	for _, step := range []string{"source", "rename"} {
		t.Run(step, func(t *testing.T) {
			dir := t.TempDir()
			src := NewSources()
			var batch []*fileFix
			for _, name := range []string{"a.go", "b.go"} {
				path := filepath.Join(dir, name)
				writeFixInput(t, path, fixInput)
				f := &fileFix{source: src.file(path), edits: []replacement{{0, 0, "// edit\n"}}}
				if err := f.stage(name == "a.go"); err != nil {
					t.Fatal(err)
				}
				batch = append(batch, f)
			}
			want := fixInput
			if step == "source" {
				want += "// changed\n"
				writeFixInput(t, batch[1].source.path, want)
			} else if err := os.Remove(batch[1].temp); err != nil {
				t.Fatal(err)
			}
			if err := installFixes(batch); err == nil || batch[0].temp != "" || batch[0].backup != "" {
				t.Errorf("expected a failed second installation and a rollback, got %v", err)
			}
			for _, f := range batch {
				f.cleanup()
			}
			checkFixFiles(t, dir, map[string]string{"a.go": fixInput, "b.go": want})
		})
	}
}
