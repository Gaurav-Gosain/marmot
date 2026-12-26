package diag

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFixSkipWholeSuggestion(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	writeFixInput(t, a, fixInput)
	writeFixInput(t, b, fixInput)
	ds := Finish([]Diagnostic{
		fixDiagnostic(fixEdit(a, 5, 5, "prefix")),
		fixDiagnostic(fixEdit(a, 5, 10, "later"), fixEdit(b, 5, 10, "later")),
		fixDiagnostic(fixEdit(a, 13, 14, "3")),
	}, NewSources(), Options{})
	done, err := ApplyFixes(ds, nil, false)
	if err != nil || len(done) != 2 {
		t.Fatalf("got %v, %v", done, err)
	}
	checkFixFiles(t, dir, map[string]string{"a.go": "package p\nvar prefixcafé = 3\n", "b.go": fixInput})
}

func TestFixLinkAliases(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.go")
	writeFixInput(t, target, fixInput)
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	for _, name := range []string{a, b} {
		if err := os.Symlink("target.go", name); err != nil {
			t.Fatal(err)
		}
	}
	ds := Finish([]Diagnostic{
		fixDiagnostic(fixEdit(a, 5, 10, "first")),
		fixDiagnostic(fixEdit(b, 5, 10, "later")),
		fixDiagnostic(fixEdit(target, 13, 14, "2")),
	}, NewSources(), Options{})
	done, err := ApplyFixes(ds, nil, false)
	if err != nil || len(done) != 2 {
		t.Fatalf("got %v, %v", done, err)
	}
	for _, name := range []string{a, b} {
		if dest, err := os.Readlink(name); err != nil || dest != "target.go" {
			t.Errorf("link changed: %q, %v", dest, err)
		}
	}
	const want = "package p\nvar first = 2\n"
	checkFixFiles(t, dir, map[string]string{"a.go": want, "b.go": want, "target.go": want})
}

// Retarget the link after the source check. Both targets have identical bytes.
func TestFixLinkChanged(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	link := filepath.Join(dir, "link.go")
	writeFixInput(t, a, fixInput)
	writeFixInput(t, b, fixInput)
	if err := os.Symlink(a, link); err != nil {
		t.Fatal(err)
	}
	old := linkBackup
	defer func() { linkBackup = old }()
	linkBackup = func(path, backup string) error {
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(b, link); err != nil {
			t.Fatal(err)
		}
		return old(path, backup)
	}
	ds := Finish([]Diagnostic{fixDiagnostic(fixEdit(link, 5, 10, "name"), fixEdit(b, 5, 10, "other"))}, NewSources(), Options{})
	rejectFix(t, ds, link, "stale")
	checkFixFiles(t, dir, map[string]string{"a.go": fixInput, "b.go": fixInput, "link.go": fixInput})
}

func TestFixBackupCopy(t *testing.T) {
	old := linkBackup
	defer func() { linkBackup = old }()
	for _, rollback := range []bool{false, true} {
		dir := t.TempDir()
		a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
		writeFixInput(t, a, fixInput)
		writeFixInput(t, b, fixInput)
		if err := os.Chmod(a, 0o750); err != nil {
			t.Fatal(err)
		}
		linkBackup = func(path, backup string) error { return os.ErrPermission }
		src := NewSources()
		var batch []*fileFix
		for _, path := range []string{a, b} {
			f := &fileFix{source: src.file(path), edits: []replacement{{0, 0, "// edit\n"}}}
			defer f.cleanup()
			if err := f.stage(path == a); err != nil {
				t.Fatal(err)
			}
			batch = append(batch, f)
		}
		if rollback {
			if err := os.Remove(batch[1].temp); err != nil {
				t.Fatal(err)
			}
		}
		if err := installFixes(batch); (err != nil) != rollback {
			t.Fatalf("rollback=%v: %v", rollback, err)
		}
		for _, f := range batch {
			f.cleanup()
		}
		want := "// edit\n" + fixInput
		if rollback {
			want = fixInput
		}
		checkFixFiles(t, dir, map[string]string{"a.go": want, "b.go": want})
		if st, err := os.Stat(a); err != nil || st.Mode().Perm() != 0o750 {
			t.Errorf("mode changed: %v, %v", st, err)
		}
	}
}
