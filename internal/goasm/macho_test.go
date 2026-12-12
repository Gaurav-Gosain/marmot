package goasm

import (
	"bufio"
	"bytes"
	"debug/macho"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// immMask is the bits of an arm64 instruction a relocation fills in.
func immMask(w uint32) uint32 {
	switch {
	case w&0x9f000000 == 0x90000000: // adrp: immlo, immhi
		return 3<<29 | 0x7ffff<<5
	case w>>26 == 0x25: // bl
		return 1<<26 - 1
	}
	return 0xfff << 10 // add (immediate), load and store (unsigned offset)
}

// TestEmitMachO is the Mach-O emission checker: the arm64 suite as
// darwin assembler text, assembled by clang; every word equals the Go
// assembler's outside the relocated fields, and each relocated word has a
// Mach-O relocation of the expected type against the expected symbol.
func TestEmitMachO(t *testing.T) {
	clang := clangFor(t)
	p, _ := emitPackage(t, "arm64", emitARM64)
	var b bytes.Buffer
	w := bufio.NewWriter(&b)
	if err := p.EmitMachO(w, emitAdapters); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s, obj := filepath.Join(dir, "p.s"), filepath.Join(dir, "p.o")
	if err := os.WriteFile(s, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(clang, "--target=arm64-apple-macos11", "-c", "-o", obj, s).CombinedOutput(); err != nil {
		t.Fatalf("clang: %v\n%s\n%s", err, out, b.String())
	}
	f, err := macho.Open(obj)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	at := map[string]macho.Symbol{}
	for _, s := range f.Symtab.Syms {
		at[s.Name] = s
	}
	o := p.objs[0]
	checked := 0
	for id := range o.syms {
		sy := &o.syms[id]
		if !sy.def || sy.aux || sy.kind != kText {
			continue
		}
		name := machoName(p.label(0, int32(id)))
		ms, ok := at[name]
		if !ok || ms.Sect == 0 {
			var names []string
			for _, s := range f.Symtab.Syms {
				names = append(names, fmt.Sprintf("%q/%d", s.Name, s.Sect))
			}
			t.Fatalf("%s: not in the object (symbols: %s)\n%s", name, strings.Join(names, " "), b.String())
		}
		sec := f.Sections[ms.Sect-1]
		d, err := sec.Data()
		if err != nil {
			t.Fatal(err)
		}
		base := ms.Value - sec.Addr
		want := o.data(int32(id))
		got := d[base : base+uint64(len(want))]
		reloc := map[uint64]bool{}
		for ri := sy.relocLo; ri < sy.relocHi; ri++ {
			r := &o.relocs[ri]
			for k := int32(0); k < int32(fieldWidth(r.typ, r.siz, false)); k += 4 {
				reloc[uint64(r.off+k)] = true
			}
		}
		for i := 0; i+4 <= len(want); i += 4 {
			gw, ww := binary.LittleEndian.Uint32(got[i:]), binary.LittleEndian.Uint32(want[i:])
			if reloc[uint64(i)] {
				m := immMask(ww)
				gw, ww = gw&^m, ww&^m
			}
			if gw != ww {
				t.Errorf("%s+%d: word %08x, want %08x", name, i, gw, ww)
			}
		}
		rel := map[uint64][]string{}
		for _, r := range sec.Relocs {
			n := ""
			if r.Extern && int(r.Value) < len(f.Symtab.Syms) {
				n = f.Symtab.Syms[r.Value].Name
			}
			rel[uint64(r.Addr)] = append(rel[uint64(r.Addr)], macho.RelocTypeARM64(r.Type).String()+" "+n)
		}
		for ri := sy.relocLo; ri < sy.relocHi; ri++ {
			r := &o.relocs[ri]
			sym := " " + machoName(p.label(0, r.sym))
			off := base + uint64(r.off)
			var want []string
			switch r.typ {
			case rCALLARM64:
				want = []string{"ARM64_RELOC_BRANCH26" + sym}
			case rADDRARM64:
				want = []string{"ARM64_RELOC_PAGE21" + sym, "ARM64_RELOC_PAGEOFF12" + sym}
			case rCALLIND:
				continue
			default:
				want = []string{"ARM64_RELOC_PAGE21" + sym, "ARM64_RELOC_PAGEOFF12" + sym}
			}
			for k, wr := range want {
				g := strings.Join(rel[off+uint64(4*k)], ",")
				if g == "" && r.typ == rCALLARM64 {
					// A call to a symbol of the same section: the assembler
					// resolves it, with no relocation. Its target must be
					// that symbol.
					w := binary.LittleEndian.Uint32(d[off:])
					imm := int64(int32(w<<6) >> 6)
					ts, ok := at[machoName(p.label(0, r.sym))]
					if dst := int64(sec.Addr+off) + 4*imm; !ok || ts.Sect != ms.Sect || uint64(dst) != ts.Value {
						t.Errorf("%s+%d: no relocation, and the branch goes to %#x, not to %s", name, r.off, dst, wr)
					}
					checked++
					continue
				}
				if !strings.Contains(g, wr) {
					t.Errorf("%s+%d: relocations %q, want %s", name, r.off+int32(4*k), g, wr)
				}
				checked++
			}
		}
	}
	if checked < 3 {
		t.Errorf("only %d relocations checked", checked)
	}
}

// machoName is the name debug/macho reports for the Mach-O symbol of label:
// "_" + label, without the "_" when label has a dot (debug/macho strips it
// from such names, for Go's own symbols).
func machoName(label string) string {
	if strings.Contains(label, ".") {
		return label
	}
	return "_" + label
}

// TestLdstText decodes the load and store forms a PCREL_LDSTn pairs with.
func TestLdstText(t *testing.T) {
	for _, c := range []struct {
		w       uint32
		op, reg string
	}{
		{0xf9400021, "ldr", "x1"},  // ldr x1, [x1]
		{0xb9400020, "ldr", "w0"},  // ldr w0, [x1]
		{0x39400020, "ldrb", "w0"}, // ldrb w0, [x1]
		{0xfd400020, "ldr", "d0"},  // ldr d0, [x1]
		{0x3dc00020, "ldr", "q0"},  // ldr q0, [x1]
		{0xf9000020, "str", "x0"},  // str x0, [x1]
		{0x91000020, "", ""},       // add: not a load or store
	} {
		if op, reg := ldstText(c.w); op != c.op || reg != c.reg {
			t.Errorf("%08x: %s %s, want %s %s", c.w, op, reg, c.op, c.reg)
		}
	}
}
