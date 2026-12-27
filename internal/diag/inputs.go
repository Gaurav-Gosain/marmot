package diag

import (
	"bytes"
	"crypto/sha256"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// BuildInputs binds edits to the bytes read during one build. Parsers
// run concurrently and different variants can read the same path.
type BuildInputs struct {
	start      time.Time
	mu         sync.Mutex
	files      map[string]input
	directives map[string]bool
}

type input struct {
	hash    [32]byte
	target  string
	changed bool
}

func NewBuildInputs() *BuildInputs {
	return &BuildInputs{start: time.Now(), files: make(map[string]input), directives: make(map[string]bool)}
}

func (b *BuildInputs) Record(path string, data []byte) {
	name, err := filepath.Abs(path)
	if err != nil {
		return
	}
	target, err := sourceTarget(path)
	in := input{sha256.Sum256(data), target, err != nil}
	dirs := directiveDirs(name, data)
	b.mu.Lock()
	defer b.mu.Unlock()
	for dir := range dirs {
		b.directives[dir] = true
	}
	if prev, ok := b.files[name]; ok && prev != in {
		in.changed = true
	}
	b.files[name] = in
}

// Build errors supply only text positions. A directive can point into
// another file, so exclude both the input directory and any named target.
func directiveDirs(path string, data []byte) map[string]bool {
	if !bytes.Contains(data, []byte("//line ")) && !bytes.Contains(data, []byte("/*line ")) {
		return nil
	}
	file := token.NewFileSet().AddFile(path, -1, len(data))
	var s scanner.Scanner
	s.Init(file, data, func(token.Position, string) {}, scanner.ScanComments)
	dirs := make(map[string]bool)
	for {
		pos, tok, lit := s.Scan()
		if tok == token.COMMENT && (strings.HasPrefix(lit, "/*line ") ||
			strings.HasPrefix(lit, "//line ") && file.PositionFor(pos, false).Column == 1) {
			dirs[filepath.Dir(path)] = true
		}
		if name := file.Position(pos).Filename; name != path && name != "" {
			dirs[filepath.Dir(name)] = true
		}
		if tok == token.EOF {
			return dirs
		}
	}
}

// Bind invalidates the snapshot if Diagnose read different bytes.
// Some diagnostics come from tools that do not expose their input.
func (b *BuildInputs) Bind(ds []Diagnostic) {
diagnostics:
	for j := range ds {
		d := &ds[j]
		for _, fx := range d.Fixes {
			for i := range fx.Edits {
				e := &fx.Edits[i]
				if e.source == nil {
					continue
				}
				name, err := filepath.Abs(e.File)
				in, recorded := b.files[name]
				if len(directiveDirs(name, e.source.data)) != 0 {
					SkipFix(d, "The file uses line directives.")
					continue diagnostics
				}
				if b.directives[filepath.Dir(name)] || b.directives[filepath.Dir(e.source.target)] {
					SkipFix(d, "Another source file uses line directives.")
					continue diagnostics
				}
				switch {
				case recorded:
					if in.changed || in.target != e.source.target || in.hash != e.Digest {
						e.source = nil
					}
				case err != nil || ChangedAfter(e.File, b.start):
					e.source = nil
				default:
					SkipFix(d, "The build did not record the source. Apply the fix manually.")
					continue diagnostics
				}
			}
		}
	}
}

// ChangedAfter also catches a write followed by a restored mtime.
func ChangedAfter(path string, start time.Time) bool {
	st, err := os.Stat(path)
	if err != nil || st.ModTime().After(start) || changeTime(st).After(start) {
		return true
	}
	link, err := os.Lstat(path)
	return err != nil || link.Mode()&os.ModeSymlink != 0 && (link.ModTime().After(start) || changeTime(link).After(start))
}
