package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// MARMOT_LAYOUT_PAD=N (opt-in, 0 to 4096, a multiple of 16) links one more
// object before all others: a function of N bytes (int3 on amd64, brk on
// arm64) that nothing calls, named marmot_layout_pad and kept against
// --gc-sections and -dead_strip. Linkers place .text in command-line order,
// so every function after it moves by N bytes. perfcmp -layout-jitter builds
// each side at several pads to tell placement from regression: the same
// code can run 1.41x slower when it starts half a cache line later (iface
// -release, the GODEBUG runtime part's 1056 bytes of runtime code).
//
// The pad is in the up-to-date stamp, the key of the linked executable, so a
// build at another pad links again; package keys do not change.

func layoutPad() (int, error) {
	v := os.Getenv("MARMOT_LAYOUT_PAD")
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 4096 || n%16 != 0 {
		return 0, fmt.Errorf("MARMOT_LAYOUT_PAD=%s: use a multiple of 16 from 0 to 4096", v)
	}
	return n, nil
}

// layoutPadText is the assembly of the pad for the target.
func layoutPadText(goos, goarch string, n int) string {
	sym := "marmot_layout_pad"
	var s strings.Builder
	if goos == "darwin" {
		sym = "_" + sym
		s.WriteString("\t.section __TEXT,__text,regular,pure_instructions\n")
		fmt.Fprintf(&s, "\t.globl %[1]s\n\t.private_extern %[1]s\n\t.no_dead_strip %[1]s\n", sym)
	} else {
		// "R": SHF_GNU_RETAIN, so --gc-sections keeps the section.
		s.WriteString("\t.section .text.marmot_layout_pad,\"axR\",@progbits\n")
		fmt.Fprintf(&s, "\t.globl %[1]s\n\t.hidden %[1]s\n", sym)
	}
	// No alignment: the linker would put up to 15 bytes of fill before an
	// aligned pad (after the crt objects' text), and the text after it would
	// move by N plus that fill (26 bytes for a pad of 16 in a dev build).
	// With none, a function aligned to 16 or less moves by exactly N, since N
	// is a multiple of 16.
	fmt.Fprintf(&s, "\t.p2align 0\n%s:\n", sym)
	if goarch == "arm64" {
		fmt.Fprintf(&s, "\t.fill %d, 4, 0xd4200000\n", n/4) // brk #0
	} else {
		fmt.Fprintf(&s, "\t.fill %d, 1, 0xcc\n", n) // int3
	}
	if goos != "darwin" {
		s.WriteString("\t.section .note.GNU-stack,\"\",@progbits\n")
	}
	return s.String()
}

// layoutPadObject assembles the pad of n bytes, or returns "" for n == 0.
func (b *build) layoutPadObject(n int) (string, error) {
	if n == 0 || b.goarch == "wasm" {
		return "", nil
	}
	src := filepath.Join(b.work, "layoutpad.s")
	obj := filepath.Join(b.work, "layoutpad.o")
	if err := os.WriteFile(src, []byte(layoutPadText(b.goos, b.goarch, n)), 0o644); err != nil {
		return "", err
	}
	args := []string{"-c", src, "-o", obj}
	if b.cross() || b.cfg.Static {
		args = append([]string{"--target=" + b.cTriple()}, args...)
	}
	c := linkClang(b.cfg.Root)
	if err := b.run(c.prog, c.args(args...)...); err != nil {
		return "", fmt.Errorf("layout pad object: %w", err)
	}
	return obj, nil
}
