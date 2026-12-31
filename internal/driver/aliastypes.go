package driver

import (
	"bufio"
	"bytes"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// aliasTypes gives the struct types a module text repeats a name: each
// outermost !llvm.struct<...> used at least minAliasUses times is defined once
// at the top ("!mt0 = !llvm.struct<...>") and referred to by name. The MLIR
// parser then parses and uniques each such type once instead of at every use
// (about 20% of parse time on large modules). Types inside string literals
// are left alone.
// MARMOT_NO_TYPEALIAS=1 turns it off.
func aliasTypes(text string) string {
	return string(appendAliasTypes(nil, text))
}

// appendAliasTypes appends text with its struct types aliased (aliasTypes)
// to dst.
func appendAliasTypes(dst []byte, text string) []byte {
	var b bytes.Buffer
	b.Write(dst)
	_ = writeAliasTypes(&b, text)
	return b.Bytes()
}

// writeAliasTypes writes text with its struct types aliased (aliasTypes) to w.
func writeAliasTypes(w io.Writer, text string) error {
	return writeAliasSegs(w, [][]byte{[]byte(text)})
}

// segText is a text made of pieces (codegen.Text), read by offset.
type segText struct {
	segs [][]byte
	off  []int // offset of each piece in the text
	n    int
}

func newSegText(segs [][]byte) *segText {
	t := &segText{}
	for _, s := range segs {
		if len(s) > 0 {
			t.segs = append(t.segs, s)
			t.off = append(t.off, t.n)
			t.n += len(s)
		}
	}
	return t
}

// piece is the index of the piece that holds offset i (i < t.n).
func (t *segText) piece(i int) int {
	return sort.Search(len(t.segs), func(k int) bool { return t.off[k]+len(t.segs[k]) > i })
}

// slice returns text[i:j]: a part of one piece, or a copy across pieces.
func (t *segText) slice(i, j int) []byte {
	if i >= j {
		return nil
	}
	k := t.piece(i)
	if j <= t.off[k]+len(t.segs[k]) {
		return t.segs[k][i-t.off[k] : j-t.off[k]]
	}
	b := make([]byte, 0, j-i)
	for ; i < j; k++ {
		e := min(j, t.off[k]+len(t.segs[k]))
		b = append(b, t.segs[k][i-t.off[k]:e-t.off[k]]...)
		i = e
	}
	return b
}

// writeRange writes text[i:j] to w.
func (t *segText) writeRange(w io.Writer, i, j int) error {
	if i >= j {
		return nil
	}
	for k := t.piece(i); i < j; k++ {
		e := min(j, t.off[k]+len(t.segs[k]))
		if _, err := w.Write(t.segs[k][i-t.off[k] : e-t.off[k]]); err != nil {
			return err
		}
		i = e
	}
	return nil
}

// structEnd returns the offset after a struct type at i in piece k, or
// zero. Check the common case directly in the piece. A piece boundary
// may split the prefix or any nested type.
func (t *segText) structEnd(k, i int) int {
	const prefix = "!llvm.struct<"
	j := i + len(prefix)
	if j > t.n {
		return 0
	}
	b := t.segs[k][i-t.off[k]:]
	if len(b) < len(prefix) {
		b = t.slice(i, j)
	}
	if !bytes.HasPrefix(b, []byte(prefix)) {
		return 0
	}
	depth := 1
	for ; k < len(t.segs); k++ {
		s, base := t.segs[k], t.off[k]
		for ; j < base+len(s); j++ {
			switch s[j-base] {
			case '<':
				depth++
			case '>':
				depth--
				if depth == 0 {
					return j + 1
				}
			case '"', '\n':
				return 0 // Leave named and multiline types alone.
			}
		}
	}
	return 0
}

// writeAliasSegs writes the text made of segs, in order, with its struct
// types aliased (aliasTypes) to w, without joining the pieces or building the
// result in memory: on tuios the copies were 1.7 GB of the driver's allocation.
func writeAliasSegs(w io.Writer, segs [][]byte) error {
	// Keep the cache headers ahead of the aliases, in the cache and in
	// work files. Each Prepend supplies one header in its own segment.
	for len(segs) > 0 && (bytes.HasPrefix(segs[0], []byte(partsHeader)) || bytes.HasPrefix(segs[0], []byte(codegen.LineBasesHeader))) {
		n := bytes.IndexByte(segs[0], '\n') + 1
		if n == 0 {
			break
		}
		if _, err := w.Write(segs[0][:n]); err != nil {
			return err
		}
		if n < len(segs[0]) {
			segs = append([][]byte{segs[0][n:]}, segs[1:]...)
			break
		}
		segs = segs[1:]
	}
	t := newSegText(segs)
	minAliasUses := 4
	if os.Getenv("MARMOT_NO_TYPEALIAS") != "" {
		minAliasUses = math.MaxInt
	}
	type span struct {
		start   int
		len, id int32
	}
	var spans []span
	ids := map[string]int32{} // the types, numbered as they come
	var uses []int            // by id
	// A reference to a large type (codegen.BigType) stands for its text.
	refs := map[string]int32{} // the ids of the references met
	var full []string          // the text of a referenced type by id, or ""
	inString := false
	// i is an absolute offset, so an escape or a type can skip bytes at the
	// start of the next piece without a cursor lookup. The text holds long
	// runs without a quote or a type, which IndexByte passes in one step.
	i := 0
	for k, s := range t.segs {
		base, end := t.off[k], t.off[k]+len(s)
		quote := -1 // the next quote at or after i in this piece (end: none)
		for i < end {
			if quote < i {
				quote = end
				if q := bytes.IndexByte(s[i-base:], '"'); q >= 0 {
					quote = i + q
				}
			}
			run := s[i-base : quote-base]
			if inString {
				if e := bytes.IndexByte(run, '\\'); e >= 0 {
					i += e + 2
				} else {
					i = quote
					if quote < end {
						inString = false
						i++
					}
				}
				continue
			}
			b := bytes.IndexByte(run, '!')
			if b < 0 {
				i = quote
				if quote < end {
					inString = true
					i++
				}
				continue
			}
			i += b
			e := t.structEnd(k, i)
			if e == 0 {
				i++
				continue
			}
			ty := t.slice(i, e)
			id, seen := int32(0), false
			if len(ty) == codegen.BigTypeRef {
				id, seen = refs[string(ty)]
			}
			if !seen {
				big, isRef := codegen.BigType(ty)
				if isRef {
					id, seen = ids[big]
				} else {
					id, seen = ids[string(ty)]
				}
				if !seen {
					id = int32(len(uses))
					if !isRef {
						big = string(ty)
					}
					ids[big] = id
					uses = append(uses, 0)
				}
				if isRef {
					refs[string(ty)] = id
					for len(full) <= int(id) {
						full = append(full, "")
					}
					full[id] = big
				}
			}
			uses[id]++
			spans = append(spans, span{i, int32(e - i), id})
			i = e
		}
	}
	var types []string
	for ty, id := range ids {
		if uses[id] >= minAliasUses {
			types = append(types, ty)
		}
	}
	sort.Strings(types)
	names := make([]string, len(uses)) // the alias of a type by id, or ""
	for k, ty := range types {
		name := "!mt" + strconv.Itoa(k)
		names[ids[ty]] = name
		if _, err := io.WriteString(w, name+" = "+ty+"\n"); err != nil {
			return err
		}
	}
	last := 0
	for _, s := range spans {
		name := names[s.id]
		if name == "" && int(s.len) == codegen.BigTypeRef && int(s.id) < len(full) {
			name = full[s.id]
		}
		if name != "" {
			if err := t.writeRange(w, last, s.start); err != nil {
				return err
			}
			if _, err := io.WriteString(w, name); err != nil {
				return err
			}
			last = s.start + int(s.len)
		}
	}
	return t.writeRange(w, last, t.n)
}

// writeModuleFile writes head and then the text made of segs, with its struct
// types aliased, to path, atomically (a temporary file renamed into place),
// through a buffer.
func writeModuleFile(path string, head []byte, segs [][]byte) error {
	_, err := writeModuleFileChecked(path, head, segs)
	return err
}

// Keep the large writes without allocating a megabyte for every module.
// Reset drops both the file and the checker before another worker gets it.
var moduleWriters = sync.Pool{New: func() any {
	return bufio.NewWriterSize(nil, 1<<20)
}}

// writeModuleFileChecked is writeModuleFile that also returns the check of
// the file (rootdir.FileCheck), for a cache entry's check file.
func writeModuleFileChecked(path string, head []byte, segs [][]byte) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return "", err
	}
	ck := rootdir.NewChecker()
	bw := moduleWriters.Get().(*bufio.Writer)
	bw.Reset(io.MultiWriter(f, ck))
	_, err = bw.Write(head)
	if err == nil {
		err = writeAliasSegs(bw, segs)
	}
	if err == nil {
		err = bw.Flush()
	}
	bw.Reset(nil)
	moduleWriters.Put(bw)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name()) // best effort: the temporary file of a failed write
		return "", err
	}
	return ck.Check(), nil
}
