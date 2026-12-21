package rootdir

import (
	"encoding/binary"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Cache entries carry a check, so that a damaged entry (cut short by a
// crash or a full disk, zeroed after a power loss, a flipped byte) reads
// as a miss instead of feeding a build. The check is the data's length and
// CRC-32C (Castagnoli, which the hardware computes). Readers never remove
// an entry whose check fails: the build makes the entry again and its
// write replaces the bad one by rename, so a reader cannot delete an entry
// that another build has just written.
//
// Entries that only marmot reads carry the check in a trailer
// (WriteEntry, ReadEntry). Entries that another program reads as they are
// (an executable the build copies out, an MLIR module the backend parses)
// keep their bytes and put the check in a file beside them, path + ".ck"
// (FileCheck, WriteCheck, EntryOK). Two builds writing one entry at once
// can leave the data of one and the check file of the other; that reads
// as a miss.
//
// The build caches and what checks them (the backend checks its own
// entries in backend/lib/Driver/WholeProgram.cpp, class Cache):
//
//	build/cache/exe-*            executables: check file; exe-*.files,
//	                             the files the build compiled: trailer
//	build/cache/mlir/*.mlir      MLIR modules: check file
//	build/cache/types/*.export   export data: trailer
//	build/cache/types/*.json     package facts: trailer
//	build/cache/types/esc/       escape tags: trailer
//	build/cache/srcstamp-*       source stamps: trailer
//	build/cache/clang-version-*, llvm-version-*: trailer
//	build/cache/backend/         objects, line tables, summaries, escape
//	                             bits, bitcode: trailer (backend)
//
// Caches whose readers already turn a bad entry into a miss keep their
// own format: file hashes and VCS state (format checks), link templates,
// the RELR probe, pcln sizes, noptr.ld, tier-1 spool files (fingerprint),
// generic deps. (Package facts and escape tags were on this list: a
// flipped byte in their JSON still parsed, so TestCacheCorrupt found
// them once warm builds read the tags.)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

const trailerMagic = "MCK1"

// trailerSize is the trailer's length: data length, CRC-32C, magic.
const trailerSize = 8 + 4 + len(trailerMagic)

// WriteEntry writes data and its trailer to path through a temporary file
// and a rename.
func WriteEntry(path string, data []byte) error {
	buf := make([]byte, 0, len(data)+trailerSize)
	buf = append(buf, data...)
	buf = binary.LittleEndian.AppendUint64(buf, uint64(len(data)))
	buf = binary.LittleEndian.AppendUint32(buf, crc32.Checksum(data, castagnoli))
	buf = append(buf, trailerMagic...)
	return writeAtomic(path, buf)
}

// ReadEntry returns the data of an entry that WriteEntry wrote, or false
// when the entry is missing or its trailer does not match.
func ReadEntry(path string) ([]byte, bool) {
	b, err := os.ReadFile(path)
	if err != nil || len(b) < trailerSize || string(b[len(b)-len(trailerMagic):]) != trailerMagic {
		return nil, false
	}
	data := b[:len(b)-trailerSize]
	t := b[len(data):]
	if binary.LittleEndian.Uint64(t) != uint64(len(data)) || binary.LittleEndian.Uint32(t[8:]) != crc32.Checksum(data, castagnoli) {
		return nil, false
	}
	return data, true
}

// Checker makes the check of data written to it, for a writer that
// streams an entry (Check gives what FileCheck gives for the same bytes).
type Checker struct {
	h hash.Hash32
	n int64
}

// NewChecker returns an empty Checker.
func NewChecker() *Checker { return &Checker{h: crc32.New(castagnoli)} }

func (c *Checker) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return c.h.Write(p)
}

// Check returns the check of the bytes written so far.
func (c *Checker) Check() string { return fmt.Sprintf("ck1 %d %08x\n", c.n, c.h.Sum32()) }

// FileCheck returns the check of the file at path, for WriteCheck.
func FileCheck(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read only
	c := NewChecker()
	if _, err := io.Copy(c, f); err != nil {
		return "", err
	}
	return c.Check(), nil
}

// WriteCheck writes the check file of path (path + ".ck"), from a check
// that FileCheck made of the same data.
func WriteCheck(path, check string) error {
	return writeAtomic(path+".ck", []byte(check))
}

// EntryOK reports whether the file at path matches its check file.
func EntryOK(path string) bool { return MatchesCheck(path, path+".ck") }

// MatchesCheck reports whether the file at path matches the check file
// ck: a pin of an entry (a link to the same data under another name)
// against the entry's check file.
func MatchesCheck(path, ck string) bool {
	want, err := os.ReadFile(ck)
	if err != nil {
		return false
	}
	return MatchesCheckValue(path, string(want))
}

// MatchesCheckValue reports whether the file at path matches want, a
// check that FileCheck returned.
func MatchesCheckValue(path, want string) bool {
	f := strings.Fields(want)
	if len(f) != 3 || f[0] != "ck1" {
		return false
	}
	if n, err := strconv.ParseInt(f[1], 10, 64); err != nil {
		return false
	} else if st, err := os.Stat(path); err != nil || st.Size() != n {
		return false
	}
	got, err := FileCheck(path)
	return err == nil && got == want
}

// writeAtomic writes path through a temporary file of its own in the same
// directory and a rename, so that a reader never sees a partial file.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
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
		_ = os.Remove(f.Name()) // best effort: the temp file of a failed write
	}
	return err
}
