package diag

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// BuildInputs binds edits to the bytes read during one build. Parsers
// run concurrently and different variants can read the same path.
type BuildInputs struct {
	start time.Time
	mu    sync.Mutex
	files map[string]input
}

type input struct {
	hash    [32]byte
	target  string
	changed bool
}

func NewBuildInputs() *BuildInputs {
	return &BuildInputs{start: time.Now(), files: make(map[string]input)}
}

func (b *BuildInputs) Record(path string, data []byte) {
	name, err := filepath.Abs(path)
	if err != nil {
		return
	}
	target, err := sourceTarget(path)
	in := input{sha256.Sum256(data), target, err != nil}
	b.mu.Lock()
	defer b.mu.Unlock()
	if prev, ok := b.files[name]; ok && prev != in {
		in.changed = true
	}
	b.files[name] = in
}

// Bind invalidates the snapshot if Diagnose read different bytes.
// Some diagnostics come from tools that do not expose their input.
func (b *BuildInputs) Bind(ds []Diagnostic) {
	for _, d := range ds {
		for _, fx := range d.Fixes {
			for i := range fx.Edits {
				e := &fx.Edits[i]
				if e.source == nil {
					continue
				}
				name, err := filepath.Abs(e.File)
				if in, ok := b.files[name]; ok {
					if in.changed || in.target != e.source.target || in.hash != sha256.Sum256(e.source.data) {
						e.source = nil
					}
				} else if err != nil || ChangedAfter(e.File, b.start) {
					e.source = nil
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
