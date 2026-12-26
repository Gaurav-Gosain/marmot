package diag

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"unicode/utf8"
)

// Applied is one fix written to disk.
type Applied struct {
	File  string `json:"file"`
	Code  string `json:"code"`
	Title string `json:"title"`
	Line  int    `json:"line"`
}

// FixError describes a rejected edit in the result of marmot fix.
type FixError struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

func (e *FixError) Error() string {
	switch e.Reason {
	case "stale":
		return e.File + " has changed since diagnosis. Run marmot fix again."
	case "overlap":
		return "Edits overlap in " + e.File + ". Apply the fixes separately."
	case "symlink":
		return e.File + " is a symbolic link. Apply the fix to the target file."
	default:
		return "The edit range in " + e.File + " is invalid. Check the file before editing it."
	}
}

type replacement struct {
	start, end int
	text       string
}

type fileFix struct {
	source *srcFile
	edits  []replacement
	data   []byte
	mode   os.FileMode
	temp   string
	backup string
}

// ApplyFixes applies the first suggestion of each selected diagnostic.
// Only machine-applicable fixes qualify unless maybe also permits
// maybe-incorrect suggestions. Validate and stage the entire batch before
// replacing any files. A rejection stops the batch.
func ApplyFixes(ds []Diagnostic, codes map[string]bool, maybe bool) ([]Applied, error) {
	files := map[string]*fileFix{}
	var batch []*fileFix
	var applied []Applied
	for _, d := range ds {
		if len(d.Fixes) == 0 || len(codes) > 0 && !codes[d.Code] {
			continue
		}
		fx := d.Fixes[0]
		if fx.Applicability != MachineApplicable && (!maybe || fx.Applicability != MaybeIncorrect) {
			continue
		}
		if len(fx.Edits) == 0 {
			continue
		}
		for _, e := range fx.Edits {
			if e.source == nil || e.source.path != e.File {
				return nil, &FixError{e.File, "stale"}
			}
			f := files[e.File]
			if f == nil {
				f = &fileFix{source: e.source}
				files[e.File] = f
				batch = append(batch, f)
			} else if !bytes.Equal(f.source.data, e.source.data) {
				return nil, &FixError{e.File, "stale"}
			}
			a := f.source.editOffset(e.Span.Line, e.Span.Col)
			b := a
			if e.Span.EndLine != 0 || e.Span.EndCol != 0 {
				b = f.source.editOffset(e.Span.EndLine, e.Span.EndCol)
			}
			if a < 0 || b < a || e.Span.File != "" && e.Span.File != e.File {
				return nil, &FixError{e.File, "invalid"}
			}
			f.edits = append(f.edits, replacement{a, b, e.NewText})
		}
		applied = append(applied, Applied{File: d.Span.File, Code: d.Code, Title: fx.Title, Line: d.Span.Line})
	}

	sort.Slice(batch, func(i, j int) bool { return batch[i].source.path < batch[j].source.path })
	for i, f := range batch {
		defer f.cleanup()
		if err := f.stage(i < len(batch)-1); err != nil {
			return nil, err
		}
	}
	if err := installFixes(batch); err != nil {
		return nil, err
	}
	return applied, nil
}

func installFixes(batch []*fileFix) error {
	for i, f := range batch {
		if err := f.replace(f.temp, f.source.data); err != nil {
			// A later rename can still fail. Restore earlier files only
			// if no one has changed the versions we installed.
			for _, p := range batch[:i] {
				if undo := p.replace(p.backup, p.data); undo != nil {
					err = errors.Join(err, fmt.Errorf("cannot restore %s: %w", p.source.path, undo))
				} else {
					p.backup = ""
				}
			}
			return err
		}
		f.temp = ""
	}
	return nil
}

// Display positions can be clamped. An edit must be on the specified
// line, at a byte boundary, and never inside a UTF-8 encoding.
func (f *srcFile) editOffset(line, col int) int {
	if line < 1 || line > len(f.lines) || col < 1 {
		return -1
	}
	start, end := f.lines[line-1], len(f.data)
	if line < len(f.lines) {
		end = f.lines[line] - 1
	}
	if col-1 > end-start {
		return -1
	}
	off := start + (col - 1)
	if off < len(f.data) && !utf8.RuneStart(f.data[off]) {
		return -1
	}
	return off
}

func (f *fileFix) stage(backup bool) error {
	path := f.source.path
	sort.Slice(f.edits, func(i, j int) bool { return f.edits[i].start < f.edits[j].start })
	var buf bytes.Buffer
	last := 0
	for i, e := range f.edits {
		// Two insertions at one position, or an insertion and a
		// replacement starting there, depend on the order of the edits.
		if e.start < last || i > 0 && e.start == f.edits[i-1].start {
			return &FixError{path, "overlap"}
		}
		buf.Write(f.source.data[last:e.start])
		buf.WriteString(e.text)
		last = e.end
	}
	buf.Write(f.source.data[last:])
	f.data = buf.Bytes()

	mode, err := checkSource(path, f.source.data)
	if err != nil {
		return err
	}
	f.mode = mode
	tmp, err := os.CreateTemp(filepath.Dir(path), ".marmot-fix-*")
	if err != nil {
		return err
	}
	f.temp = tmp.Name()
	_, err = tmp.Write(f.data)
	if err == nil {
		err = tmp.Chmod(f.mode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("cannot write the fix for %s: %w", path, err)
	}
	// Keep the original inode for rollback until the last rename succeeds.
	if backup {
		if err := os.Link(path, f.temp+".orig"); err != nil {
			return err
		}
		f.backup = f.temp + ".orig"
	}
	return nil
}

func (f *fileFix) replace(from string, expected []byte) error {
	path := f.source.path
	mode, err := checkSource(path, expected)
	if err != nil {
		return err
	}
	if mode != f.mode {
		return &FixError{path, "stale"}
	}
	return os.Rename(from, path)
}

// Check before staging and again immediately before each rename. Rename
// checks only directory permissions, so require write access to the file
// too, without truncating it.
func checkSource(path string, expected []byte) (os.FileMode, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, &FixError{path, "stale"}
	}
	if err != nil {
		return 0, err
	}
	// Rename would replace a symlink itself, while reading it follows
	// the target. Refuse to change either one.
	if st.Mode()&os.ModeSymlink != 0 {
		return 0, &FixError{path, "symlink"}
	}
	if !st.Mode().IsRegular() || st.Size() != int64(len(expected)) {
		return 0, &FixError{path, "stale"}
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return 0, err
	}
	data, err := io.ReadAll(file)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return 0, err
	}
	if !bytes.Equal(data, expected) {
		return 0, &FixError{path, "stale"}
	}
	return st.Mode(), nil
}

func (f *fileFix) cleanup() {
	if f.temp != "" {
		_ = os.Remove(f.temp)
	}
	if f.backup != "" {
		_ = os.Remove(f.backup)
	}
}
