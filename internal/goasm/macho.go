package goasm

import (
	"bufio"
	"fmt"
)

// Mach-O (darwin/arm64). The Mach-O assembler has no .reloc, so each
// relocated instruction is written as text with the symbol (adrp with
// @PAGE, the add or load/store after it with @PAGEOFF, bl) and the rest
// stays bytes. The instruction text must encode to the Go assembler's
// word outside the relocated field (TestEmitMachO). C names carry a
// leading underscore.

// mo is the Mach-O assembler name of symbol name.
func mo(name string) string { return q("_" + name) }

// ldstText is the mnemonic and register of a load or store with an
// unsigned 12-bit offset (the instruction after the adrp of an
// R_ARM64_PCREL_LDSTn), or "" for another instruction.
func ldstText(w uint32) (op, reg string) {
	if w>>27&7 != 7 || w>>24&3 != 1 {
		return "", ""
	}
	size, v, opc := w>>30, w>>26&1, w>>22&3
	rt := int(w & 31)
	gp := func(x bool) string {
		if rt == 31 {
			if x {
				return "xzr"
			}
			return "wzr"
		}
		if x {
			return fmt.Sprintf("x%d", rt)
		}
		return fmt.Sprintf("w%d", rt)
	}
	if v == 1 {
		pre := [...]string{"b", "h", "s", "d"}[size]
		switch {
		case opc == 0:
			return "str", fmt.Sprintf("%s%d", pre, rt)
		case opc == 1:
			return "ldr", fmt.Sprintf("%s%d", pre, rt)
		case size == 0 && opc == 2:
			return "str", fmt.Sprintf("q%d", rt)
		case size == 0 && opc == 3:
			return "ldr", fmt.Sprintf("q%d", rt)
		}
		return "", ""
	}
	switch size<<2 | opc {
	case 0<<2 | 0:
		return "strb", gp(false)
	case 0<<2 | 1:
		return "ldrb", gp(false)
	case 0<<2 | 2:
		return "ldrsb", gp(true)
	case 0<<2 | 3:
		return "ldrsb", gp(false)
	case 1<<2 | 0:
		return "strh", gp(false)
	case 1<<2 | 1:
		return "ldrh", gp(false)
	case 1<<2 | 2:
		return "ldrsh", gp(true)
	case 1<<2 | 3:
		return "ldrsh", gp(false)
	case 2<<2 | 0:
		return "str", gp(false)
	case 2<<2 | 1:
		return "ldr", gp(false)
	case 2<<2 | 2:
		return "ldrsw", gp(true)
	case 3<<2 | 0:
		return "str", gp(true)
	case 3<<2 | 1:
		return "ldr", gp(true)
	}
	return "", ""
}

func xreg(r uint32, sp bool) string {
	if r == 31 {
		if sp {
			return "sp"
		}
		return "xzr"
	}
	return fmt.Sprintf("x%d", r)
}

// symOff is "sym+add" for the Mach-O assembler.
func symOff(sym string, add int64) string {
	if add == 0 {
		return sym
	}
	return fmt.Sprintf("(%s%+d)", sym, add)
}

// machoInsns writes the instruction text of relocation r at d[off:].
func machoInsns(w *bufio.Writer, r *relocRow, d []byte, sym string) error {
	word := func(i int) uint32 {
		b := d[int(r.off)+4*i:]
		return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
	}
	s := symOff(sym, r.add)
	switch r.typ {
	case rCALLARM64:
		if word(0)>>26 != 0x25 {
			return fmt.Errorf("goasm: not a bl at %d", r.off)
		}
		fmt.Fprintf(w, "\tbl %s\n", s)
		return nil
	case rADDRARM64, rARM64_PCREL_LDST8, rARM64_PCREL_LDST16, rARM64_PCREL_LDST32, rARM64_PCREL_LDST64, rARM64_GOTPCREL:
	default:
		return fmt.Errorf("goasm: relocation type %d on Mach-O", r.typ)
	}
	w0, w1 := word(0), word(1)
	if w0&0x9f000000 != 0x90000000 {
		return fmt.Errorf("goasm: not an adrp at %d", r.off)
	}
	page, pageoff := "@PAGE", "@PAGEOFF"
	if r.typ == rARM64_GOTPCREL {
		page, pageoff = "@GOTPAGE", "@GOTPAGEOFF"
	}
	fmt.Fprintf(w, "\tadrp %s, %s%s\n", xreg(w0&31, false), s, page)
	rn := xreg(w1>>5&31, true)
	if r.typ == rADDRARM64 {
		if w1&0xffc00000 != 0x91000000 {
			return fmt.Errorf("goasm: not a 64-bit add at %d", r.off+4)
		}
		fmt.Fprintf(w, "\tadd %s, %s, %s%s\n", xreg(w1&31, true), rn, s, pageoff)
		return nil
	}
	op, reg := ldstText(w1)
	if op == "" {
		return fmt.Errorf("goasm: not a load or store at %d", r.off+4)
	}
	fmt.Fprintf(w, "\t%s %s, [%s, %s%s]\n", op, reg, rn, s, pageoff)
	return nil
}

// EmitMachO writes the package's assembly as assembler text for
// darwin/arm64, with the same symbols, trampolines and support symbols as
// EmitELF.
func (p *Package) EmitMachO(w *bufio.Writer, adapters []Adapter) error {
	if p.GOARCH != "arm64" {
		return fmt.Errorf("goasm: Mach-O for %s", p.GOARCH)
	}
	for oi, o := range p.objs {
		for id := range o.syms {
			s := &o.syms[id]
			if !s.def || s.aux {
				continue
			}
			l := mo(p.label(int32(oi), int32(id)))
			d := o.data(int32(id))
			align := max(s.align, 1)
			switch s.kind {
			case kText:
				w.WriteString("\t.section __TEXT,__text,regular,pure_instructions\n")
				align = max(align, 16)
			case kRodata:
				w.WriteString("\t.section __TEXT,__const\n")
			case kNoptrdata, kData:
				w.WriteString("\t.section __DATA,__data\n")
			case kNoptrbss:
				fmt.Fprintf(w, "\t.private_extern %s\n\t.globl %s\n\t.zerofill __DATA,__bss,%s,%d,%d\n", l, l, l, max(s.size, 1), log2(align))
				continue
			default:
				return fmt.Errorf("goasm: %s: %s: symbol kind %d", p.Path, o.name(int32(id)), s.kind)
			}
			fmt.Fprintf(w, "\t.p2align %d\n\t.private_extern %s\n\t.globl %s\n%s:\n", log2(align), l, l, l)
			at := 0
			for ri := s.relocLo; ri < s.relocHi; ri++ {
				r := &o.relocs[ri]
				if r.typ == rCALLIND {
					continue
				}
				t := mo(p.label(int32(oi), r.sym))
				writeBytes(w, d[at:int(r.off)])
				if s.kind == kText {
					if err := machoInsns(w, r, d, t); err != nil {
						return fmt.Errorf("%v in %s", err, o.name(int32(id)))
					}
					at = int(r.off) + int(fieldWidth(r.typ, r.siz, false))
					continue
				}
				if r.typ != rADDR {
					return fmt.Errorf("goasm: %s: data relocation type %d", o.name(int32(id)), r.typ)
				}
				dir := ".quad"
				if r.siz == 4 {
					dir = ".long"
				}
				fmt.Fprintf(w, "\t%s %s\n", dir, symOff(t, r.add))
				at = int(r.off) + int(r.siz)
			}
			writeBytes(w, d[at:])
			if n := int64(s.size) - int64(len(d)); s.kind != kText && n > 0 {
				fmt.Fprintf(w, "\t.space %d\n", n)
			}
		}
	}
	for _, a := range adapters {
		if _, ok := p.defs[a.Name]; !ok {
			return fmt.Errorf("goasm: %s: no TEXT symbol", a.Name)
		}
		if a.Frame%8 != 0 || a.Results > a.Frame || a.Frame > maxFrame {
			return fmt.Errorf("goasm: %s: frame %d results %d", a.Name, a.Frame, a.Results)
		}
		t := mo(TrampName(a.Name))
		fmt.Fprintf(w, "\t.section __TEXT,__text,regular,pure_instructions\n\t.p2align 4\n\t.private_extern %s\n\t.globl %s\n%s:\n", t, t, t)
		trampARM64(w, a, mo(fakeG)+"@PAGE", mo(fakeG)+"@PAGEOFF", mo(bodyName(a.Name)))
	}
	g, ms := mo(fakeG), mo(morestack)
	fmt.Fprintf(w, "\t.section __DATA,__data\n\t.p2align 6\n\t.private_extern %[1]s\n\t.globl %[1]s\n\t.weak_definition %[1]s\n%[1]s:\n\t.space %[2]d\n", g, fakeGSize)
	fmt.Fprintf(w, "\t.section __TEXT,__text,regular,pure_instructions\n\t.p2align 2\n\t.private_extern %[1]s\n\t.globl %[1]s\n\t.weak_definition %[1]s\n%[1]s:\n\tbrk #0x1\n", ms)
	return w.Flush()
}
