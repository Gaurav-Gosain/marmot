package driver

import (
	"bufio"
	"bytes"
	"context"
	"debug/elf"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Build-time init snapshot (MARMOT_INIT_SNAPSHOT=1, codegen/snapshot.go,
// runtime/core/src/snap.c). The link runs twice: B0 is the program with an
// empty snapshot. B0 runs here in runner mode and writes the heap of the
// package inits that read no input from outside the program. The second
// link adds that heap as data (snap.o) and gives B1. B1 must keep every
// address of B0 (the snapshot sections come after everything else); if it
// does not, or anything else fails, the output is B0, which runs every init
// at start as usual.

// initSnapshot reports whether this build makes an init snapshot.
func (b *build) initSnapshot() bool {
	return os.Getenv("MARMOT_INIT_SNAPSHOT") == "1" && b.cfg.Emit == "exe" && !b.cross() &&
		b.goarch != "wasm" && !b.cfg.Race && !b.cfg.Static && !b.traceV2() && !b.msample() && !b.mapdir() && (runtime.GOOS == "linux" || runtime.GOOS == "darwin")
}

const snapLinkerScript = `SECTIONS
{
  .marmot_snap : ALIGN(16384)
  {
    *(.marmot_snap.ptr)
    *(.marmot_snap.tab)
    *(.marmot_snap.obj)
  }
}
INSERT AFTER .bss;
`

// snapLinkArgs are the extra linker arguments of a snapshot build: on ELF
// the script that puts the snapshot sections after .bss. Mach-O needs
// none: the sections are in a segment of their own, __SNAP, which ld64
// puts after __DATA.
func (b *build) snapLinkArgs() []string {
	if b.snapScript == "" || b.goos == "darwin" {
		return nil
	}
	return []string{"-Wl,-T," + b.snapScript}
}

// linkSnapshot links out with an init snapshot (see above).
func (b *build) linkSnapshot(objs []string, out string, link func(objs []string, out string) error) error {
	dir := filepath.Join(b.work, "snap")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b.snapScript = filepath.Join(dir, "snap.ld")
	if err := os.WriteFile(b.snapScript, []byte(snapLinkerScript), 0o644); err != nil {
		return err
	}
	empty := filepath.Join(dir, "empty.o")
	if err := b.assembleSnap(&snapDump{}, filepath.Join(dir, "empty.s"), empty, true); err != nil {
		return err
	}
	b0 := filepath.Join(dir, "b0.exe")
	if err := link(append(append([]string{}, objs...), empty), b0); err != nil {
		return err
	}
	fallback := func(why string, args ...any) error {
		b.logf("init snapshot: none ("+why+")", args...)
		return os.Rename(b0, out)
	}
	t0 := time.Now()
	d, runs, err := b.runSnapshot(b0, dir)
	runTime := time.Since(t0)
	if err != nil {
		return fallback("%v", err)
	}
	if len(d.globs) == 0 {
		return fallback("no package init before the first one that reads the environment: %s", d.cutWhy)
	}
	snapObj := filepath.Join(dir, "snap.o")
	t1 := time.Now()
	if err := b.assembleSnap(d, filepath.Join(dir, "snap.s"), snapObj, false); err != nil {
		return fallback("%v", err)
	}
	b1 := filepath.Join(dir, "b1.exe")
	if err := link(append(append([]string{}, objs...), snapObj), b1); err != nil {
		return fallback("second link: %v", err)
	}
	if err := sameLayout(b0, b1); err != nil {
		if os.Getenv("MARMOT_SNAPSHOT_KEEP") != "" {
			_ = os.Rename(b1, out+".b1")
			_ = copyFile(b0, out+".b0")
		}
		return fallback("the second link moved code or data: %v", err)
	}
	linkTime := time.Since(t1)
	var size int
	for _, o := range d.objs {
		size += len(o.data)
	}
	b.logf("init snapshot: %d variables, %d objects (%d bytes), %d maps; runner %v (%d runs), assembly and second link %v; cut: %s",
		len(d.globs), len(d.objs), size, len(d.maps), runTime.Round(time.Millisecond), runs, linkTime.Round(time.Millisecond), d.cutWhy)
	if os.Getenv("MARMOT_SNAPSHOT_KEEP") != "" {
		_ = os.Rename(b0, out+".b0")
	}
	return os.Rename(b1, out)
}

// runSnapshot runs B0 in runner mode until it writes a dump: a run that
// reports a cut runs again with that cut.
func (b *build) runSnapshot(b0, dir string) (*snapDump, int, error) {
	dumpPath := filepath.Join(dir, "dump")
	cut, why := "", "none: every init is in the snapshot"
	for run := 1; run <= 8; run++ {
		os.Remove(dumpPath)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		cmd := exec.CommandContext(ctx, b0)
		cmd.Args[0] = snapArgv0
		cmd.Dir = dir
		// The runner sees no environment of the build: an init that reads a
		// variable records it as unset, and the snapshot holds only where
		// it is unset at start (snap.c recorded inputs). No value of the
		// build machine reaches the executable.
		cmd.Env = []string{"MARMOT_SNAPSHOT_RUN=" + dumpPath, "MARMOT_SNAPSHOT_CUT=" + cut}
		for _, k := range []string{"MARMOT_SNAPSHOT_CUTPKG", "MARMOT_SNAPSHOT_SURVEY", "MARMOT_SNAPSHOT_GRAPH"} {
			if v := os.Getenv(k); v != "" {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
		tracePath := dumpPath + ".trace"
		if os.Getenv("MARMOT_SNAPSHOT_TRACE") != "" {
			cmd.Env = append(cmd.Env, "MARMOT_SNAPSHOT_TRACEFILE="+tracePath)
		}
		var outBuf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &outBuf, &outBuf
		err := cmd.Run()
		cancel()
		code := -1
		var ee *exec.ExitError
		if err == nil {
			code = 0
		} else if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			return nil, run, fmt.Errorf("runner: %v", err)
		}
		switch code {
		case 0:
			if data, err := os.ReadFile(tracePath); err == nil {
				for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
					b.logf("init snapshot trace: %s", snapNameTargets(b0, l))
				}
			}
			d, err := readSnapDump(dumpPath)
			if err != nil {
				return nil, run, err
			}
			d.cutWhy = why
			return d, run, nil
		case 3, 4:
			data, err := os.ReadFile(dumpPath)
			if err != nil {
				return nil, run, fmt.Errorf("runner exit %d without a result", code)
			}
			f := strings.SplitN(strings.TrimSpace(string(data)), " ", 3)
			if len(f) < 3 || f[0] != "cut" {
				return nil, run, fmt.Errorf("runner: bad result %q", data)
			}
			if f[1] == cut {
				return nil, run, fmt.Errorf("runner: the cut at package %s did not hold (%s)", cut, f[2])
			}
			cut, why = f[1], snapNameTargets(b0, f[2])
		default:
			msg := strings.TrimSpace(outBuf.String())
			if len(msg) > 300 {
				msg = msg[:300]
			}
			return nil, run, fmt.Errorf("runner exit %d: %s", code, snapNameTargets(b0, msg))
		}
	}
	return nil, 8, fmt.Errorf("runner: no stable cut in 8 runs")
}

type snapRel struct {
	word   uint32
	kind   uint8 // 1: object, 2: image, 3: os.Args[0] patch slot
	target uint64
	addend uint64
}

type snapGlob struct {
	pkg      uint32
	imageOff uint64
	size     uint64
	data     []byte // rounded up to 8
	rels     []snapRel
}

type snapObj struct {
	id     uint32
	noscan bool
	data   []byte
	rels   []snapRel
}

// snapInput is an environment variable that a snapshot init read, with
// the hash of its value in the runner (snap.c env_hash; 0: not set).
type snapInput struct {
	key  string
	hash uint64
}

type snapDump struct {
	imageBase uint64
	feat      [6]uint64 // CPU features of the build machine (snap.c cpu_features)
	hashkey   uint64    // runtime.hashkey of the runner
	inputs    []snapInput
	globs     []snapGlob
	objs      []snapObj
	maps      []uint32
	cutWhy    string
}

// readSnapDump reads the runner's dump (format in snap.c).
func readSnapDump(path string) (*snapDump, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	var magic [8]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil || string(magic[:7]) != "MSNAPv1" {
		return nil, fmt.Errorf("dump: bad header")
	}
	le := binary.LittleEndian
	var e error
	u8 := func() uint8 {
		c, err := r.ReadByte()
		if err != nil && e == nil {
			e = err
		}
		return c
	}
	u32 := func() uint32 {
		var b [4]byte
		if _, err := io.ReadFull(r, b[:]); err != nil && e == nil {
			e = err
		}
		return le.Uint32(b[:])
	}
	u64 := func() uint64 {
		var b [8]byte
		if _, err := io.ReadFull(r, b[:]); err != nil && e == nil {
			e = err
		}
		return le.Uint64(b[:])
	}
	bytesOf := func(n uint64) []byte {
		n = (n + 7) &^ 7
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil && e == nil {
			e = err
		}
		return b
	}
	rels := func() []snapRel {
		n := u32()
		out := make([]snapRel, n)
		for i := range out {
			out[i] = snapRel{word: u32(), kind: u8(), target: u64(), addend: u64()}
		}
		return out
	}
	d := &snapDump{imageBase: u64()}
	for i := range d.feat {
		d.feat[i] = u64()
	}
	d.hashkey = u64()
	for e == nil {
		switch k := u8(); k {
		case 'G':
			g := snapGlob{pkg: u32(), imageOff: u64(), size: u64()}
			g.data = bytesOf(g.size)
			g.rels = rels()
			d.globs = append(d.globs, g)
		case 'O':
			o := snapObj{id: u32()}
			size := u64()
			o.noscan = u8() != 0
			o.data = bytesOf(size)
			o.rels = rels()
			if int(o.id) != len(d.objs) {
				return nil, fmt.Errorf("dump: object %d out of order", o.id)
			}
			d.objs = append(d.objs, o)
		case 'M':
			d.maps = append(d.maps, u32())
		case 'I':
			k := make([]byte, u32())
			for i := range k {
				k[i] = u8()
			}
			d.inputs = append(d.inputs, snapInput{key: string(k), hash: u64()})
		case 'E':
			return d, nil
		default:
			if e == nil {
				return nil, fmt.Errorf("dump: bad record %q", k)
			}
		}
	}
	return nil, fmt.Errorf("dump: %v", e)
}

// snapArgv0 is the runner's argv[0] (snap.c SNAP_ARGV0): string headers
// that point at it become patch slots for os.Args[0].
const snapArgv0 = " ./x100//Snap.Argv0_Sentinel-v1/prog.exe"

// countKind counts the relocations of kind k.
func countKind(rels []snapRel, k uint8) int {
	n := 0
	for _, r := range rels {
		if r.kind == k {
			n++
		}
	}
	return n
}

const snapMagic = 0x31764e414e534d4d // "MMSNANv1", snap.c SNAP_MAGIC

// assembleSnap writes the snapshot as assembly and assembles it. empty:
// only marmot_snapdata, nil (the runner link B0).
func (b *build) assembleSnap(d *snapDump, sPath, oPath string, empty bool) error {
	f, err := os.Create(sPath)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<20)
	le := binary.LittleEndian
	// ELF: sections .marmot_snap.*, local labels .L*, the image base
	// __ehdr_start. Mach-O: segment __SNAP, local labels L*, the image base
	// the mach header, C names with a leading underscore.
	secPtr, secTab, secObj := ".section .marmot_snap.ptr,\"aw\",@progbits", ".section .marmot_snap.tab,\"aw\",@progbits", ".section .marmot_snap.obj,\"aw\",@progbits"
	sym, base := "marmot_snapdata", "__ehdr_start"
	if b.goos == "darwin" {
		secPtr, secTab, secObj = ".section __SNAP,__ptr", ".section __SNAP,__tab", ".section __SNAP,__obj"
		sym, base = "_marmot_snapdata", "__mh_execute_header"
	}
	fmt.Fprintf(w, "\t%s\n\t.globl %s\n\t.p2align 3\n%s:\n", secPtr, sym, sym)
	if empty {
		// The same sections as a full snapshot, so the second link adds no
		// section headers (Mach-O: more load commands would move __text).
		fmt.Fprintf(w, "\t.quad 0\n")
		fmt.Fprintf(w, "\t%s\n\t.p2align 4\n\t.quad 0\n", secTab)
		fmt.Fprintf(w, "\t%s\n\t.p2align 14\n\t.quad 0\n", secObj)
	} else {
		fmt.Fprintf(w, "\t.quad .Lsnap_tab\n")
		fmt.Fprintf(w, "\t%s\n\t.p2align 4\n.Lsnap_tab:\n", secTab)
		nargv0 := 0
		for _, g := range d.globs {
			nargv0 += countKind(g.rels, 3)
		}
		for _, o := range d.objs {
			nargv0 += countKind(o.rels, 3)
		}
		feat := make([]string, len(d.feat))
		for i, x := range d.feat {
			feat[i] = fmt.Sprint(x)
		}
		one := func(v any) []string { return []string{fmt.Sprint(v)} }
		for _, v := range snapHeaderWords(map[string][]string{
			"magic": one(uint64(snapMagic)), "nglobs": one(len(d.globs)), "globs": one(".Lsnap_globs"),
			"nmaps": one(len(d.maps)), "maps": one(".Lsnap_maps"), "lo": one(".Lsnap_lo"), "hi": one(".Lsnap_hi"),
			"feat": feat, "hashkey": one(d.hashkey), "ninputs": one(len(d.inputs)), "inputs": one(".Lsnap_inputs"),
			"nargv0": one(nargv0), "argv0": one(".Lsnap_argv0"),
		}) {
			fmt.Fprintf(w, "\t.quad %s\n", v)
		}
		// The header (snap.c snap_data) ends here: the tables follow it
		// (TestSnapHeaderLayout).
		fmt.Fprintf(w, ".Lsnap_inputs:\n")
		for i, in := range d.inputs {
			fmt.Fprintf(w, "\t.quad %d, .Lsnap_k%d, %d\n", len(in.key), i, in.hash)
		}
		for i, in := range d.inputs {
			fmt.Fprintf(w, ".Lsnap_k%d:\n\t.ascii %q\n", i, in.key)
		}
		fmt.Fprintf(w, "\t.p2align 3\n")
		fmt.Fprintf(w, ".Lsnap_argv0:\n")
		for i := range nargv0 {
			fmt.Fprintf(w, "\t.quad .Lsnap_a%d\n", i)
		}
		fmt.Fprintf(w, ".Lsnap_globs:\n")
		for i, g := range d.globs {
			fmt.Fprintf(w, "\t.quad %d, %d, .Lsnap_g%d\n", g.imageOff, g.size, i)
		}
		fmt.Fprintf(w, ".Lsnap_maps:\n")
		for _, m := range d.maps {
			fmt.Fprintf(w, "\t.quad .Lsnap_o%d\n", m)
		}
		slot := 0
		words := func(data []byte, rels []snapRel) {
			ri := 0
			for i := 0; i < len(data)/8; i++ {
				if ri < len(rels) && int(rels[ri].word) == i {
					r := rels[ri]
					ri++
					if r.kind == 1 {
						fmt.Fprintf(w, "\t.quad .Lsnap_o%d+%d\n", r.target, r.addend)
					} else if r.kind == 3 {
						// os.Args[0]: apply fills the slot (data pointer) at start.
						fmt.Fprintf(w, ".Lsnap_a%d:\n\t.quad 0\n", slot)
						slot++
					} else {
						fmt.Fprintf(w, "\t.quad %s+%d\n", base, r.target)
					}
					continue
				}
				fmt.Fprintf(w, "\t.quad %d\n", le.Uint64(data[i*8:]))
			}
		}
		for i, g := range d.globs {
			fmt.Fprintf(w, "\t.p2align 3\n.Lsnap_g%d:\n", i)
			words(g.data, g.rels)
		}
		fmt.Fprintf(w, "\t%s\n\t.p2align 14\n.Lsnap_lo:\n", secObj)
		for _, o := range d.objs {
			fmt.Fprintf(w, "\t.p2align 4\n.Lsnap_o%d:\n", o.id)
			words(o.data, o.rels)
		}
		fmt.Fprintf(w, ".Lsnap_hi:\n")
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if b.goos == "darwin" {
		// Mach-O local labels start with L, not .L.
		src, err := os.ReadFile(sPath)
		if err != nil {
			return err
		}
		if err := os.WriteFile(sPath, bytes.ReplaceAll(src, []byte(".Lsnap_"), []byte("Lsnap_")), 0o644); err != nil {
			return err
		}
	}
	return b.run(llvmTool("clang"), "-c", "-o", oPath, sPath)
}

// sameLayout checks that every allocated section of b0 other than the
// snapshot's has the same address, size and contents in b1.
func sameLayout(b0, b1 string) error {
	if runtime.GOOS == "darwin" {
		return sameLayoutMachO(b0, b1)
	}
	f0, err := elf.Open(b0)
	if err != nil {
		return err
	}
	defer f0.Close()
	f1, err := elf.Open(b1)
	if err != nil {
		return err
	}
	defer f1.Close()
	if f0.Entry != f1.Entry {
		return fmt.Errorf("entry %#x vs %#x", f0.Entry, f1.Entry)
	}
	for _, s0 := range f0.Sections {
		if s0.Flags&elf.SHF_ALLOC == 0 || strings.HasPrefix(s0.Name, ".marmot_snap") {
			continue
		}
		s1 := f1.Section(s0.Name)
		if s1 == nil || s1.Addr != s0.Addr || s1.Size != s0.Size {
			return fmt.Errorf("section %s", s0.Name)
		}
		if s0.Type == elf.SHT_NOBITS {
			continue
		}
		d0, err0 := s0.Data()
		d1, err1 := s1.Data()
		if err0 != nil || err1 != nil || !bytes.Equal(d0, d1) {
			return fmt.Errorf("section %s contents (first difference at %#x)", s0.Name, s0.Addr+uint64(firstDiff(d0, d1)))
		}
	}
	return nil
}

func firstDiff(a, b []byte) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

// sameLayoutMachO is sameLayout for Mach-O: every section outside __SNAP
// and __LINKEDIT (the signature, symbols and fixups) is the same.
func sameLayoutMachO(b0, b1 string) error {
	f0, err := macho.Open(b0)
	if err != nil {
		return err
	}
	defer f0.Close()
	f1, err := macho.Open(b1)
	if err != nil {
		return err
	}
	defer f1.Close()
	for _, s0 := range f0.Sections {
		if s0.Seg == "__SNAP" || s0.Seg == "__LINKEDIT" {
			continue
		}
		var s1 *macho.Section
		for _, s := range f1.Sections {
			if s.Seg == s0.Seg && s.Name == s0.Name {
				s1 = s
			}
		}
		if s1 == nil || s1.Addr != s0.Addr || s1.Size != s0.Size {
			return fmt.Errorf("section %s,%s", s0.Seg, s0.Name)
		}
		if typ := s0.Flags & 0xff; typ == 0x1 || typ == 0xc || typ == 0x12 { // zerofill, gb_zerofill, thread_local_zerofill
			continue
		}
		d0, err0 := s0.Data()
		d1, err1 := s1.Data()
		if err0 != nil || err1 != nil || !bytes.Equal(d0, d1) {
			return fmt.Errorf("section %s,%s contents", s0.Seg, s0.Name)
		}
	}
	return nil
}

// snapNameTargets replaces each "image+0xOFF" in a runner message with
// the symbol of b0 at that offset from the image base.
func snapNameTargets(b0, msg string) string {
	re := regexp.MustCompile(`image\+0x([0-9a-f]+)`)
	return re.ReplaceAllStringFunc(msg, func(s string) string {
		off, err := strconv.ParseUint(s[len("image+0x"):], 16, 64)
		if err != nil || off == 0 {
			return s
		}
		if name := snapSymbolAt(b0, off); name != "" {
			return name
		}
		return s
	})
}

// snapSymbolAt names the symbol of exe that holds image base + off.
func snapSymbolAt(exe string, off uint64) string {
	type sym struct {
		name       string
		addr, size uint64
	}
	var syms []sym
	var base uint64
	if f, err := elf.Open(exe); err == nil {
		defer f.Close()
		for _, p := range f.Progs {
			if p.Type == elf.PT_LOAD && p.Off == 0 {
				base = p.Vaddr
			}
		}
		ss, _ := f.Symbols()
		for _, s := range ss {
			syms = append(syms, sym{s.Name, s.Value, s.Size})
		}
	} else if f, err := macho.Open(exe); err == nil {
		defer f.Close()
		if seg := f.Segment("__TEXT"); seg != nil {
			base = seg.Addr
		}
		if f.Symtab != nil {
			for _, s := range f.Symtab.Syms {
				syms = append(syms, sym{s.Name, s.Value, 0})
			}
		}
	}
	addr := base + off
	best, bestAddr := "", uint64(0)
	for _, s := range syms {
		if s.addr <= addr && (s.size == 0 || addr < s.addr+s.size) && s.addr >= bestAddr && s.name != "" {
			best, bestAddr = s.name, s.addr
		}
	}
	if best == "" {
		return ""
	}
	if addr != bestAddr {
		return fmt.Sprintf("%s+%d", best, addr-bestAddr)
	}
	return best
}
