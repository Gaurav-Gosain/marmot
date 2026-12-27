package diag

import (
	"os"
	"path/filepath"
	"strings"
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
	f := &fileFix{source: NewSources().file(link), aliases: map[string]bool{link: true}, data: []byte("edit")}
	defer f.cleanup()
	if err := f.stage(true); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(b, link); err != nil {
		t.Fatal(err)
	}
	if err := installFixes([]*fileFix{f}); err == nil {
		t.Fatal("accepted a new symlink target")
	}
	f.cleanup()
	checkFixFiles(t, dir, map[string]string{"a.go": fixInput, "b.go": fixInput, "link.go": fixInput})
}

func TestFixBackupCopy(t *testing.T) {
	for _, rollback := range []bool{false, true} {
		dir := t.TempDir()
		a, b := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
		writeFixInput(t, a, fixInput)
		writeFixInput(t, b, fixInput)
		if err := os.Chmod(a, 0o750); err != nil {
			t.Fatal(err)
		}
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

func TestFixFailedRestore(t *testing.T) {
	for _, mode := range []string{"rename", "in place", "partial write"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			stage := func(name string) *fileFix {
				path := filepath.Join(dir, name)
				writeFixInput(t, path, fixInput)
				f := &fileFix{source: NewSources().file(path), data: []byte("edited")}
				if err := f.stage(true); err != nil {
					t.Fatal(err)
				}
				return f
			}
			a, b := stage("a.go"), stage("b.go")
			a.inPlace = mode != "rename"
			b.inPlace = true
			backup := a.backup
			write := overwrite
			defer func() { overwrite = write }()
			overwrite = func(path string, data []byte) error {
				if path == b.source.target && string(data) == "edited" {
					if mode == "rename" {
						// A concurrent save prevents a rename during rollback.
						writeFixInput(t, a.source.target, "concurrent")
					}
					return os.ErrPermission
				}
				if path == a.source.target && (mode == "partial write" || string(data) == fixInput) {
					if err := write(path, data[:2]); err != nil {
						t.Fatal(err)
					}
					return os.ErrPermission
				}
				return write(path, data)
			}
			err := installFixes([]*fileFix{a, b})
			a.cleanup()
			b.cleanup()
			if err == nil || !strings.Contains(err.Error(), backup) {
				t.Errorf("missing backup path %q in %v", backup, err)
			}
			want := map[string]string{"rename": "concurrent", "in place": "edited", "partial write": fixInput[:2]}
			checkFixFiles(t, dir, map[string]string{"a.go": want[mode], "b.go": fixInput, filepath.Base(backup): fixInput})
		})
	}
}

func TestFixVerifiedBatch(t *testing.T) {
	for _, action := range []string{"accept", "reject", "concurrent"} {
		t.Run(action, func(t *testing.T) {
			dir := t.TempDir()
			var files []FileChange
			for _, name := range []string{"a.go", "z.go"} {
				path := filepath.Join(dir, name)
				writeFixInput(t, path, fixInput)
				files = append(files, FileChange{Path: path, Before: []byte(fixInput), After: []byte("edited")})
			}
			ok, err := WriteVerified(files, func() bool {
				for _, file := range files {
					if data, _ := os.ReadFile(file.Path); string(data) != "edited" {
						t.Errorf("not installed: %s", file.Path)
					}
				}
				if action == "concurrent" {
					writeFixInput(t, files[1].Path, "concurrent")
				}
				return action == "accept"
			})
			if ok != (action == "accept") || (err != nil) != (action == "concurrent") {
				t.Fatalf("accepted=%v, error %v", ok, err)
			}
			want := map[string]string{"a.go": fixInput, "z.go": fixInput}
			if ok {
				want["a.go"], want["z.go"] = "edited", "edited"
			}
			if action == "concurrent" {
				backups, _ := filepath.Glob(filepath.Join(dir, ".marmot-fix-*"))
				if len(backups) != 1 || !strings.Contains(err.Error(), backups[0]) || !strings.Contains(err.Error(), files[1].Path) {
					t.Fatalf("missing restore path: %v, backups %v", err, backups)
				}
				want["z.go"] = "concurrent"
				want[filepath.Base(backups[0])] = fixInput
			}
			checkFixFiles(t, dir, want)
		})
	}
}
