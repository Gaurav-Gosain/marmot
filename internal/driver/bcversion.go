package driver

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/marmot/internal/cgo"
)

// The runtime bitcode (rtcore.bc) is linked into -release programs by the
// backend. Bitcode from another LLVM than the backend's can name things
// the backend does not know: clang 23 names the intrinsic
// llvm.returnaddress.p0, LLVM 22 keeps it as a plain symbol, and the link
// fails far from the cause (undefined reference to llvm.returnaddress.p0).
// That happened when runtime/core was built with the system clang instead of
// the backend's LLVM. checkRuntimeBitcode stops the build with the cause,
// with or without MARMOT_MIXED (which only turns off the source stamps).

// checkRuntimeBitcode fails when the bitcode file bc was made by an LLVM
// with another major version than the backend's.
func (b *build) checkRuntimeBitcode(bc string) error {
	key := cgo.FileSig(bc) + "\n" + cgo.FileSig(b.backendPath())
	if v, ok := bcChecks.Load(key); ok {
		if v == errNoMismatch {
			return nil
		}
		return v.(error)
	}
	err := b.checkRuntimeBitcode1(bc)
	if err == nil {
		err = errNoMismatch
	}
	bcChecks.Store(key, err)
	if err == errNoMismatch {
		return nil
	}
	return err
}

var (
	bcChecks      sync.Map // cgo.FileSig(bc) and cgo.FileSig(backend) -> error or errNoMismatch
	errNoMismatch = errors.New("no mismatch")
)

func (b *build) checkRuntimeBitcode1(bc string) error {
	prod, err := bitcodeProducer(bc)
	if err != nil || !strings.HasPrefix(prod, "LLVM") {
		return nil // no producer to compare: an unusual bitcode file, not a known mismatch
	}
	got := strings.TrimPrefix(prod, "LLVM")
	want := b.backendLLVMVersion()
	if want == "" || llvmMajor(got) == llvmMajor(want) {
		return nil
	}
	prefix := "<the backend's LLVM>"
	if d, _ := LLVMBin(); d != "" {
		prefix = filepath.Dir(d)
	}
	return fmt.Errorf("%s was built by LLVM %s, but the backend uses LLVM %s. Build the runtime again with the backend's LLVM: make -C runtime/core LLVM=%s", bc, got, want, prefix)
}

func llvmMajor(v string) string {
	major, _, _ := strings.Cut(v, ".")
	return major
}

func (b *build) backendPath() string {
	return filepath.Join(b.cfg.Root, "build", "bin", "marmot-backend")
}

// backendLLVMVersion is the LLVM version marmot-backend is built with
// (its --version), "" when it cannot tell. It is kept in build/cache per
// backend file, so a build runs the backend for it once.
func (b *build) backendLLVMVersion() string {
	be := b.backendPath()
	sum := sha256.Sum256([]byte(cgo.FileSig(be)))
	file := filepath.Join(b.cfg.Root, "build", "cache", "llvm-version-"+hex.EncodeToString(sum[:12]))
	if data, err := os.ReadFile(file); err == nil {
		return strings.TrimSpace(string(data))
	}
	out, err := exec.Command(be, "--version").CombinedOutput()
	if err != nil {
		return ""
	}
	m := reLLVMVersion.FindSubmatch(out)
	if m == nil {
		return ""
	}
	v := string(m[1])
	if os.MkdirAll(filepath.Dir(file), 0o755) == nil {
		_ = os.WriteFile(file, []byte(v+"\n"), 0o644) // a cache: a failed write runs --version next time
	}
	return v
}

var reLLVMVersion = regexp.MustCompile(`LLVM version ([0-9][0-9A-Za-z.+-]*)`)

// bitcodeProducer returns the producer string of an LLVM bitcode file, as
// its identification block records it ("LLVM22.1.8").
func bitcodeProducer(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read only
	// The identification block comes first: the start of the file is enough.
	head := func(off int64) []byte {
		buf := make([]byte, 1<<16)
		n, _ := f.ReadAt(buf, off)
		return buf[:n]
	}
	data := head(0)
	// The wrapper header of Darwin bitcode: magic, version, offset, size.
	if len(data) >= 20 && binary.LittleEndian.Uint32(data) == 0x0B17C0DE {
		data = head(int64(binary.LittleEndian.Uint32(data[8:])))
	}
	if len(data) < 8 || string(data[:4]) != "BC\xc0\xde" {
		return "", errors.New("not LLVM bitcode")
	}
	r := &bitReader{data: data, pos: 32}
	for !r.end() {
		if r.fixed(2) != 1 { // ENTER_SUBBLOCK
			return "", errors.New("bitcode: no block")
		}
		id := r.vbr(8)
		width := int(r.vbr(4))
		r.align32()
		words := r.fixed(32)
		if id != 13 { // IDENTIFICATION_BLOCK_ID
			r.pos += int(words) * 32
			continue
		}
		return r.identification(width)
	}
	return "", errors.New("bitcode: no identification block")
}

type abbrevOp struct {
	kind  int // 0 literal, 1 fixed, 2 vbr, 3 array, 4 char6, 5 blob
	value uint64
}

func (r *bitReader) identification(width int) (string, error) {
	var abbrevs [][]abbrevOp
	for !r.end() {
		switch id := r.fixed(width); id {
		case 0: // END_BLOCK
			return "", errors.New("bitcode: identification block without a string")
		case 2: // DEFINE_ABBREV
			n := int(r.vbr(5))
			var ops []abbrevOp
			for i := 0; i < n; i++ {
				if r.fixed(1) == 1 {
					ops = append(ops, abbrevOp{0, r.vbr(8)})
					continue
				}
				switch enc := int(r.fixed(3)); enc {
				case 1, 2:
					ops = append(ops, abbrevOp{enc, r.vbr(5)})
				case 3, 4, 5:
					ops = append(ops, abbrevOp{kind: enc})
				default:
					return "", fmt.Errorf("bitcode: abbreviation encoding %d", enc)
				}
			}
			abbrevs = append(abbrevs, ops)
		case 3: // UNABBREV_RECORD
			code, n := r.vbr(6), int(r.vbr(6))
			vals := make([]uint64, n)
			for i := range vals {
				vals[i] = r.vbr(6)
			}
			if code == 1 {
				return valuesString(vals), nil
			}
		default:
			if int(id)-4 >= len(abbrevs) {
				return "", fmt.Errorf("bitcode: abbreviation %d", id)
			}
			vals, err := r.record(abbrevs[id-4])
			if err != nil {
				return "", err
			}
			if len(vals) > 0 && vals[0] == 1 { // IDENTIFICATION_CODE_STRING
				return valuesString(vals[1:]), nil
			}
		}
	}
	return "", errors.New("bitcode: truncated")
}

// record reads an abbreviated record: its code and operands.
func (r *bitReader) record(ops []abbrevOp) ([]uint64, error) {
	var vals []uint64
	for i := 0; i < len(ops); i++ {
		switch op := ops[i]; op.kind {
		case 3: // array: a length, then elements of the next operand
			if i+1 >= len(ops) {
				return nil, errors.New("bitcode: array without element")
			}
			n := int(r.vbr(6))
			for range n {
				vals = append(vals, r.scalar(ops[i+1]))
			}
			i++
		case 5: // blob
			n := int(r.vbr(6))
			r.align32()
			for range n {
				vals = append(vals, r.fixed(8))
			}
			r.align32()
		default:
			vals = append(vals, r.scalar(op))
		}
	}
	return vals, nil
}

func (r *bitReader) scalar(op abbrevOp) uint64 {
	switch op.kind {
	case 0:
		return op.value
	case 1:
		return r.fixed(int(op.value))
	case 2:
		return r.vbr(int(op.value))
	case 4:
		const char6 = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._"
		return uint64(char6[r.fixed(6)])
	}
	return 0
}

func valuesString(vals []uint64) string {
	b := make([]byte, len(vals))
	for i, v := range vals {
		b[i] = byte(v)
	}
	return string(b)
}

// bitReader reads an LLVM bitstream: fields of bits, least significant
// first. Reading past the end gives zeros, and end reports it.
type bitReader struct {
	data []byte
	pos  int // in bits
}

func (r *bitReader) end() bool { return r.pos >= len(r.data)*8 }

func (r *bitReader) fixed(n int) uint64 {
	var v uint64
	for i := 0; i < n; i++ {
		byteIdx := r.pos >> 3
		if byteIdx < len(r.data) && r.data[byteIdx]>>(r.pos&7)&1 == 1 {
			v |= 1 << i
		}
		r.pos++
	}
	return v
}

func (r *bitReader) vbr(n int) uint64 {
	var v uint64
	hi := uint64(1) << (n - 1)
	for shift := 0; shift < 64; shift += n - 1 {
		piece := r.fixed(n)
		v |= (piece &^ hi) << shift
		if piece&hi == 0 || r.end() {
			break
		}
	}
	return v
}

func (r *bitReader) align32() { r.pos = (r.pos + 31) &^ 31 }
