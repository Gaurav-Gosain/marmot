package diag

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/mod/modfile"
)

// FixScope is the set of main modules selected by the Go environment.
// Resolve physical paths as well as checking the spelling in the edit.
type FixScope struct {
	modules     map[string]bool
	cache, root string
}

func NewFixScope(dir string) (*FixScope, error) {
	cmd := exec.Command("go", "env", "-json", "GOMOD", "GOWORK", "GOMODCACHE", "GOROOT")
	cmd.Dir = physicalDir(dir)
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("cannot find the modules for marmot fix: %w", err)
	}
	var env struct{ GOMOD, GOWORK, GOMODCACHE, GOROOT string }
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, err
	}
	scope := &FixScope{modules: map[string]bool{}, cache: physicalDir(env.GOMODCACHE), root: physicalDir(env.GOROOT)}
	if env.GOWORK != "" && env.GOWORK != "off" {
		text, err := os.ReadFile(env.GOWORK)
		if err != nil {
			return nil, err
		}
		work, err := modfile.ParseWork(env.GOWORK, text, nil)
		if err != nil {
			return nil, err
		}
		for _, use := range work.Use {
			d := use.Path
			if !filepath.IsAbs(d) {
				d = filepath.Join(filepath.Dir(env.GOWORK), d)
			}
			scope.modules[physicalDir(d)] = true
		}
	} else if env.GOMOD != "" && env.GOMOD != os.DevNull {
		scope.modules[physicalDir(filepath.Dir(env.GOMOD))] = true
	}
	return scope, nil
}

func physicalDir(dir string) string {
	if target, err := sourceTarget(dir); err == nil {
		return target
	}
	return dir
}

func underDir(path, dir string) bool {
	return dir != "" && (path == dir || strings.HasPrefix(path, dir+string(filepath.Separator)))
}

func (s *FixScope) outside(path string) string {
	if underDir(path, s.cache) {
		return "The file is in the module cache."
	}
	if underDir(path, s.root) {
		return "The file is in GOROOT."
	}
	if strings.Contains(filepath.ToSlash(path), "/vendor/") {
		return "The file is in a vendor directory."
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if s.modules[dir] {
			return ""
		}
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); !os.IsNotExist(err) || dir == filepath.Dir(dir) {
			// The nearest module may be reached through a directory link.
			// Never walk past a nested module to find a matching ancestor.
			if err == nil && s.modules[physicalDir(dir)] {
				return ""
			}
			break
		}
	}
	return "The file is outside the main modules."
}

var generatedHeader = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.\r?$`)

// Exclude the whole suggestion when even one of its edits is unsafe.
func (s *FixScope) Skip(d *Diagnostic) bool {
	if len(d.Fixes) == 0 {
		return false
	}
	for _, e := range d.Fixes[0].Edits {
		if reason := s.reason(e); reason != "" {
			SkipFix(d, reason)
			return true
		}
	}
	return false
}

func (s *FixScope) reason(e Edit) string {
	path, err := filepath.Abs(e.File)
	if err != nil {
		return "The file path is invalid."
	}
	target, err := sourceTarget(path)
	if err != nil {
		return ""
	} // the writer reports missing or stale inputs
	if reason := s.outside(path); reason != "" {
		return reason
	}
	if reason := s.outside(target); reason != "" {
		return reason
	}
	st, err := os.Stat(target)
	if err != nil || !st.Mode().IsRegular() {
		return "The file is unavailable."
	}
	if reason := linkReason(st); reason != "" {
		return reason
	}
	if st.Mode().Perm()&0222 == 0 {
		return "The file has no write permission bits."
	}
	var text []byte
	if e.source != nil {
		text = e.source.data
	} else if text, err = os.ReadFile(target); err != nil {
		return "The file is unreadable."
	}
	// A Go string can contain an example of the marker. Only a comment
	// before the package declaration marks a generated Go file.
	generated := generatedHeader.Match(text)
	if strings.HasSuffix(target, ".go") {
		file, err := parser.ParseFile(token.NewFileSet(), target, text, parser.PackageClauseOnly|parser.ParseComments)
		if err == nil {
			generated = ast.IsGenerated(file)
		}
	}
	if generated {
		return "The file is generated."
	}
	return ""
}

// WriteSkipped prints the original finding and the reason in text mode.
// JSON mode includes the reason in the diagnostic's notes.
func (r *Reporter) WriteSkipped(ds []Diagnostic) {
	for i := range ds {
		d := &ds[i]
		if d.skipped {
			if r.Mode == ModeJSON {
				_ = WriteJSON(r.W, ds[i:i+1])
				continue
			}
			fmt.Fprintf(r.W, "%s:%d: %s\n%s\n", RelPath(r.Dir, d.Span.File), d.Span.Line, d.Message, d.Notes[len(d.Notes)-1])
		}
	}
}

// SkipFix retains the finding and explains why no edits were made.
func SkipFix(d *Diagnostic, reason string) {
	d.Notes = append(d.Notes, "Skipped this fix. "+reason)
	d.Fixes = nil
	d.Rendered = ""
	d.skipped = true
}
