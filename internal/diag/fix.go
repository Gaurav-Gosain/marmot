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

// MaxFixRounds limits chains of suggestions that keep changing the same files.
const MaxFixRounds = 20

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
		return "Edits in one fix overlap in " + e.File + ". Apply the fix manually."
	default:
		return "The edit range in " + e.File + " is invalid. Check the file before editing it."
	}
}

type replacement struct {
	start, end int
	text       string
}

func (x replacement) overlaps(y replacement) bool {
	return x.start == y.start || x.start < y.end && y.start < x.end
}

type fileFix struct {
	aliases map[string]bool
	source  *srcFile
	edits   []replacement
	data    []byte
	mode    os.FileMode
	temp    string
	backup  string
	inPlace bool
	staged  os.FileInfo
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
		// Check a suggestion as a unit. A conflict with an earlier
		// suggestion can be retried after the next diagnosis.
		type pending struct {
			file *fileFix
			name string
			edit replacement
		}
		var group []pending
		conflict := false
		changed := false
		for _, e := range fx.Edits {
			r, err := e.source.replacement(e)
			if err != nil {
				return nil, err
			}
			f := files[e.source.target]
			if f == nil {
				f = &fileFix{source: e.source, aliases: make(map[string]bool)}
				files[e.source.target] = f
			} else if !bytes.Equal(f.source.data, e.source.data) {
				return nil, &FixError{e.File, "stale"}
			}
			changed = changed || string(f.source.data[r.start:r.end]) != e.NewText
			for _, prev := range group {
				if prev.file == f && r.overlaps(prev.edit) {
					return nil, &FixError{e.File, "overlap"}
				}
			}
			for _, prev := range f.edits {
				if r.overlaps(prev) {
					conflict = true
				}
			}
			group = append(group, pending{f, e.File, r})
		}
		if conflict || !changed {
			continue
		}
		for _, p := range group {
			f := p.file
			if len(f.edits) == 0 {
				batch = append(batch, f)
			}
			f.aliases[p.name] = true
			f.edits = append(f.edits, p.edit)
		}
		first := fx.Edits[0]
		applied = append(applied, Applied{File: first.File, Code: d.Code, Title: fx.Title, Line: first.Span.Line})
	}

	if _, err := writeBatch(batch, nil); err != nil {
		return nil, err
	}
	return applied, nil
}

// FileChange is a formatted analyzer edit with its original content and
// the target resolved when the analyzer read the file.
type FileChange struct {
	Path, Target  string
	Before, After []byte
}

// WriteFiles installs a batch with the same checks and staging used by ApplyFixes.
func WriteFiles(changes []FileChange) error {
	_, err := WriteVerified(changes, nil)
	return err
}

// WriteVerified keeps all originals until verify accepts the installed batch.
// A false result with no error means that every original was restored.
func WriteVerified(changes []FileChange, verify func() bool) (bool, error) {
	files := map[string]*fileFix{}
	var batch []*fileFix
	for _, c := range changes {
		target, err := sourceTarget(c.Path)
		if err != nil || c.Target != "" && c.Target != target {
			return false, &FixError{c.Path, "stale"}
		}
		if f := files[target]; f != nil {
			if !bytes.Equal(f.source.data, c.Before) || !bytes.Equal(f.data, c.After) {
				return false, &FixError{c.Path, "overlap"}
			}
			f.aliases[c.Path] = true
			continue
		}
		f := &fileFix{source: &srcFile{path: c.Path, target: target, data: c.Before}, data: c.After, aliases: map[string]bool{c.Path: true}}
		files[target] = f
		batch = append(batch, f)
	}
	return writeBatch(batch, verify)
}

func writeBatch(batch []*fileFix, verify func() bool) (accepted bool, err error) {
	sort.Slice(batch, func(i, j int) bool { return batch[i].source.target < batch[j].source.target })
	for i, f := range batch {
		defer f.cleanup()
		if err := f.stage(verify != nil || i < len(batch)-1); err != nil {
			return false, err
		}
	}
	if err := installFixes(batch); err != nil {
		return false, err
	}
	if verify == nil {
		return true, nil
	}
	// Restore before cleanup even if verification panics.
	defer func() {
		if !accepted {
			err = errors.Join(err, restoreFixes(batch))
		}
	}()
	return verify(), nil
}

func installFixes(batch []*fileFix) error {
	for i, f := range batch {
		if err := f.replace(f.temp, f.source.data); err != nil {
			return errors.Join(err, restoreFixes(batch[:i]))
		}
		f.temp = ""
		f.staged = nil // Rollback checks the installed bytes instead.
	}
	return nil
}

// Restore every unchanged file even if a concurrent save prevents another
// restore. Each failure leaves its own original in the named backup.
func restoreFixes(batch []*fileFix) error {
	var err error
	for _, f := range batch {
		if undo := f.replace(f.backup, f.data); undo != nil {
			err = errors.Join(err, f.restoreError(undo))
		} else {
			f.backup = ""
		}
	}
	return err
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

func (f *srcFile) replacement(e Edit) (replacement, error) {
	if f == nil || f.path != e.File || e.Digest != f.digest {
		return replacement{}, &FixError{e.File, "stale"}
	}
	a := f.editOffset(e.Span.Line, e.Span.Col)
	b := a
	if e.Span.EndLine != 0 || e.Span.EndCol != 0 {
		b = f.editOffset(e.Span.EndLine, e.Span.EndCol)
	}
	if a < 0 || b < a || e.Span.File != "" && e.Span.File != e.File {
		return replacement{}, &FixError{e.File, "invalid"}
	}
	return replacement{a, b, e.NewText}, nil
}

// EditedSource applies analyzer edits in memory with the same input,
// position and overlap checks as the build fixer.
func EditedSource(path string, data []byte, edits []Edit) ([]byte, error) {
	f := sourceBytes(path, data)
	rs := make([]replacement, 0, len(edits))
	for _, e := range edits {
		r, err := f.replacement(e)
		if err != nil {
			return nil, err
		}
		// Some analyzers emit an empty insertion at a deletion boundary.
		if r.start == r.end && r.text == "" {
			continue
		}
		rs = append(rs, r)
	}
	return f.edited(rs)
}

func (f *srcFile) edited(edits []replacement) ([]byte, error) {
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var buf bytes.Buffer
	last := 0
	for i, e := range edits {
		if i > 0 && edits[i-1].overlaps(e) {
			return nil, &FixError{f.path, "overlap"}
		}
		buf.Write(f.data[last:e.start])
		buf.WriteString(e.text)
		last = e.end
	}
	buf.Write(f.data[last:])
	return buf.Bytes(), nil
}

func (f *fileFix) stage(backup bool) error {
	path := f.source.target
	if len(f.edits) > 0 {
		data, err := f.source.edited(f.edits)
		if err != nil {
			return err
		}
		f.data = data
	}

	mode, err := checkSource(path, f.source.data, nil)
	if err != nil {
		return err
	}
	f.mode = mode
	f.staged, err = os.Lstat(path)
	if err != nil {
		return err
	}
	f.temp, err = stageData(path, f.data)
	if err != nil {
		return err
	}
	f.inPlace, err = keepInode(path, f.temp)
	if err != nil {
		return err
	}
	if f.inPlace || backup {
		// An independent copy keeps the source link count unchanged.
		f.backup, err = stageData(path, f.source.data)
		if err == nil && !f.inPlace {
			f.inPlace, err = keepInode(path, f.backup)
		}
	}
	return err
}

func stageData(path string, data []byte) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".marmot-fix-*")
	if err != nil {
		return "", err
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return "", fmt.Errorf("cannot write the fix for %s: %w", path, err)
	}
	return tmp.Name(), nil
}

// Cleanup must not remove the original after a failed restore.
func (f *fileFix) restoreError(err error) error {
	backup := f.backup
	f.backup = ""
	return fmt.Errorf("cannot restore %s: %w. Recover the original from %s.", f.source.path, err, backup)
}

func (f *fileFix) replace(from string, expected []byte) error {
	path := f.source.target
	var data []byte
	if f.inPlace {
		var err error
		data, err = os.ReadFile(from)
		if err != nil {
			return err
		}
	}
	mode, err := checkSource(path, expected, f.staged)
	if err != nil {
		return err
	}
	if mode != f.mode {
		return &FixError{path, "stale"}
	}
	// Follow the diagnosed link only while it still points to the same
	// target. Rollback always restores the actual destination we wrote.
	if from == f.temp {
		for name := range f.aliases {
			if target, err := sourceTarget(name); err != nil || target != path {
				return &FixError{name, "stale"}
			}
		}
	}
	if f.inPlace {
		if err := overwrite(path, data); err != nil {
			if undo := overwrite(path, expected); undo != nil {
				if from == f.temp {
					undo = f.restoreError(undo)
				}
				return errors.Join(err, undo)
			}
			return err
		}
		_ = os.Remove(from)
		return nil
	}
	// A concurrent save between the last check and rename can still be lost.
	return os.Rename(from, path)
}

// Check before staging and again immediately before each rename. Rename
// checks only directory permissions, so require write access to the file
// too, without truncating it.
func checkSource(path string, expected []byte, staged os.FileInfo) (os.FileMode, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, &FixError{path, "stale"}
	}
	if err != nil {
		return 0, err
	}
	if staged != nil && (!os.SameFile(staged, st) || metadataChanged(staged, st)) {
		return 0, &FixError{path, "stale"}
	}
	if !st.Mode().IsRegular() || st.Size() != int64(len(expected)) {
		return 0, &FixError{path, "stale"}
	}
	if reason := linkReason(st); reason != "" {
		return 0, fmt.Errorf("%s: %s Check the file before editing it.", path, reason)
	}
	if st.Mode().Perm()&0222 == 0 {
		return 0, &os.PathError{Op: "write", Path: path, Err: os.ErrPermission}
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

// Do not truncate until all replacement bytes have been written. Keep
// the backup until the write, sync and close have all succeeded.
var overwrite = func(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = file.WriteAt(data, 0)
	if err == nil {
		err = file.Truncate(int64(len(data)))
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}
