package goasm

import (
	"bufio"
	"bytes"
	"debug/elf"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The emission suite: a leaf with a Go variable and a static, a function
// with the stack check that calls the leaf (asm to asm), on both targets.
const emitAMD64 = "#include \"textflag.h\"\n" +
	"DATA tabMD<>+0(SB)/8, $7\n" +
	"GLOBL tabMD<>(SB), RODATA, $8\n" +
	"TEXT MDleaf(SB), NOSPLIT, $0-16\n" +
	"\tMOVQ a+0(FP), AX\n" +
	"\tADDQ MDglob(SB), AX\n" +
	"\tADDQ tabMD<>(SB), AX\n" +
	"\tMOVQ AX, ret+8(FP)\n" +
	"\tRET\n" +
	"TEXT MDchecked(SB), $256-16\n" +
	"\tMOVQ a+0(FP), AX\n" +
	"\tMOVQ AX, 0(SP)\n" +
	"\tCALL MDleaf(SB)\n" +
	"\tMOVQ 8(SP), AX\n" +
	"\tSHLQ $1, AX\n" +
	"\tMOVQ AX, ret+8(FP)\n" +
	"\tRET\n"

const emitARM64 = "#include \"textflag.h\"\n" +
	"DATA tabMD<>+0(SB)/8, $7\n" +
	"GLOBL tabMD<>(SB), RODATA, $8\n" +
	"TEXT MDleaf(SB), NOSPLIT, $0-16\n" +
	"\tMOVD a+0(FP), R0\n" +
	"\tMOVD MDglob(SB), R1\n" +
	"\tADD R1, R0\n" +
	"\tMOVD $tabMD<>(SB), R1\n" +
	"\tMOVD (R1), R1\n" +
	"\tADD R1, R0\n" +
	"\tMOVD R0, ret+8(FP)\n" +
	"\tRET\n" +
	"TEXT MDchecked(SB), $256-16\n" +
	"\tMOVD a+0(FP), R0\n" +
	"\tMOVD R0, 8(RSP)\n" +
	"\tCALL MDleaf(SB)\n" +
	"\tMOVD 16(RSP), R0\n" +
	"\tLSL $1, R0\n" +
	"\tMOVD R0, ret+8(FP)\n" +
	"\tRET\n"

const emitMain = "#include <stdio.h>\n#include <stdint.h>\n" +
	"uint64_t glob __asm__(\"example.com/p.glob\") = 5;\n" +
	"extern void leaf(void *) __asm__(\"LEAFT\");\n" +
	"extern void checked(void *) __asm__(\"CHECKT\");\n" +
	"int main(void) {\n" +
	"\tuint64_t f[2] = {10, 0}, g[2] = {20, 0};\n" +
	"\tleaf(f);\n\tchecked(g);\n" +
	"\tprintf(\"%llu %llu\\n\", (unsigned long long)f[1], (unsigned long long)g[1]);\n" +
	"\treturn 0;\n}\n"

var emitAdapters = []Adapter{{"example.com/p.leaf", 16, 8}, {"example.com/p.checked", 16, 8}}

func clangFor(t *testing.T) string {
	// The clang of the LLVM marmot builds with: a clang first in PATH can
	// be another LLVM (a Swift toolchain's clang 17 on the build host).
	if d := os.Getenv("LLVM_BIN"); d != "" {
		c := filepath.Join(d, "clang")
		if _, err := os.Stat(c); err != nil {
			t.Fatalf("LLVM_BIN has no clang: %v", err)
		}
		return c
	}
	c, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("no clang in PATH")
	}
	return c
}

// emitPackage assembles src with go tool asm, classifies and emits it.
func emitPackage(t *testing.T, arch, src string) (*Package, string) {
	o, err := readObject(assemble(t, arch, strings.ReplaceAll(src, "MD", "·")))
	if err != nil {
		t.Fatal(err)
	}
	p, err := newPackage("example.com/p", []*Object{o})
	if err != nil {
		t.Fatal(err)
	}
	rows, first := p.classify(func(n string) bool { return n == "example.com/p.glob" })
	if first >= 0 {
		r := rows[first]
		t.Fatalf("classify: %s: %v", o.name(r.sym), r.why)
	}
	var b bytes.Buffer
	w := bufio.NewWriter(&b)
	if err := p.EmitELF(w, emitAdapters); err != nil {
		t.Fatal(err)
	}
	return p, b.String()
}

type relaRow struct {
	off uint64
	typ string
	sym string
	add int64
}

// relas reads the RELA relocations of section sec of f.
func relas(t *testing.T, f *elf.File, sec int, arch string) []relaRow {
	syms, err := f.Symbols()
	if err != nil {
		t.Fatal(err)
	}
	var out []relaRow
	for _, s := range f.Sections {
		if s.Type != elf.SHT_RELA || int(s.Info) != sec {
			continue
		}
		d, err := s.Data()
		if err != nil {
			t.Fatal(err)
		}
		for ; len(d) >= 24; d = d[24:] {
			info := binary.LittleEndian.Uint64(d[8:])
			r := relaRow{off: binary.LittleEndian.Uint64(d), add: int64(binary.LittleEndian.Uint64(d[16:]))}
			if arch == "amd64" {
				r.typ = elf.R_X86_64(uint32(info)).String()
			} else {
				r.typ = elf.R_AARCH64(uint32(info)).String()
			}
			if i := info >> 32; i > 0 {
				r.sym = syms[i-1].Name
			}
			out = append(out, r)
		}
	}
	return out
}

// TestEmitELF is the emission checker: the assembled bytes of every
// symbol equal the Go assembler's, and every relocation is the ELF
// relocation, symbol and addend the mapping gives.
func TestEmitELF(t *testing.T) {
	clang := clangFor(t)
	for _, c := range []struct{ arch, src, triple string }{
		{"amd64", emitAMD64, "x86_64-linux-gnu"},
		{"arm64", emitARM64, "aarch64-linux-gnu"},
	} {
		t.Run(c.arch, func(t *testing.T) {
			p, text := emitPackage(t, c.arch, c.src)
			dir := t.TempDir()
			s, obj := filepath.Join(dir, "p.s"), filepath.Join(dir, "p.o")
			if err := os.WriteFile(s, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(clang, "--target="+c.triple, "-c", "-o", obj, s).CombinedOutput(); err != nil {
				t.Fatalf("clang: %v\n%s\n%s", err, out, text)
			}
			f, err := elf.Open(obj)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			syms, err := f.Symbols()
			if err != nil {
				t.Fatal(err)
			}
			at := map[string]elf.Symbol{}
			for _, s := range syms {
				at[s.Name] = s
			}
			o := p.objs[0]
			checked := 0
			for id := range o.syms {
				sy := &o.syms[id]
				if !sy.def || sy.aux {
					continue
				}
				l := p.label(0, int32(id))
				es, ok := at[l]
				if !ok || int(es.Section) >= len(f.Sections) {
					t.Fatalf("%s: not in the object", l)
				}
				sec := f.Sections[es.Section]
				want := o.data(int32(id))
				if sec.Type != elf.SHT_NOBITS {
					d, err := sec.Data()
					if err != nil {
						t.Fatal(err)
					}
					if got := d[es.Value : es.Value+uint64(len(want))]; !bytes.Equal(got, want) {
						t.Errorf("%s: bytes differ\n got %x\nwant %x", l, got, want)
					}
				}
				rel := map[uint64]relaRow{}
				for _, r := range relas(t, f, int(es.Section), c.arch) {
					rel[r.off] = r
				}
				for ri := sy.relocLo; ri < sy.relocHi; ri++ {
					r := &o.relocs[ri]
					if r.typ == rCALLIND {
						continue
					}
					for _, e := range elfRelocs(r.typ, r.siz, c.arch == "amd64") {
						off := es.Value + uint64(r.off) + uint64(e.delta)
						g, ok := rel[off]
						w := relaRow{off, e.name, p.label(0, r.sym), r.add + e.adj}
						if !ok || g != w {
							t.Errorf("%s+%d: relocation %+v, want %+v", l, r.off+e.delta, g, w)
						}
						checked++
					}
				}
			}
			if checked < 4 {
				t.Errorf("only %d relocations checked", checked)
			}
		})
	}
}

// TestEmitRun links the emission for the host with a C main and runs it:
// the trampolines, the fake g under the stack check (TLS slot on amd64,
// x28 on arm64), an asm to asm call, a Go variable and a static.
func TestEmitRun(t *testing.T) {
	src := map[string]string{"amd64": emitAMD64, "arm64": emitARM64}[runtime.GOARCH]
	if runtime.GOOS != "linux" || src == "" {
		t.Skip("runs on linux/amd64 and linux/arm64")
	}
	clang := clangFor(t)
	_, text := emitPackage(t, runtime.GOARCH, src)
	dir := t.TempDir()
	s, c, exe := filepath.Join(dir, "p.s"), filepath.Join(dir, "main.c"), filepath.Join(dir, "x")
	if err := os.WriteFile(s, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	main := strings.NewReplacer("LEAFT", TrampName("example.com/p.leaf"), "CHECKT", TrampName("example.com/p.checked")).Replace(emitMain)
	if err := os.WriteFile(c, []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, pie := range []string{"-no-pie", "-pie"} {
		if out, err := exec.Command(clang, pie, "-o", exe, c, s).CombinedOutput(); err != nil {
			t.Fatalf("clang %s: %v\n%s", pie, err, out)
		}
		out, err := exec.Command(exe).CombinedOutput()
		if err != nil || string(out) != "22 64\n" {
			t.Errorf("%s: %q %v, want 22 64", pie, out, err)
		}
	}
}
