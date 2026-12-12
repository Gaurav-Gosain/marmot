package goasm

import (
	"bufio"
	"fmt"
	"hash/fnv"
	"strings"
)

// Adapter is one Go function whose body is an assembly TEXT symbol: Name
// is its Go name, Frame the ABI0 argument frame (FuncInfo Args, rounded up
// to 8) and Results the offset of the first result in it.
type Adapter struct {
	Name    string
	Frame   uint32
	Results uint32
}

// Support symbols, one copy per link (ELF comdat groups).
const (
	fakeG     = "marmot_goasm_fakeg"     // a zero g: stackguard0 0, so the stack check passes
	gSlot     = "marmot_goasm_g"         // amd64: the TLS slot the stack check loads g from
	morestack = "marmot_goasm_morestack" // the target of morestack calls, never reached
	fakeGSize = 512
)

// bodyName is the assembly body of Go function name.
func bodyName(name string) string { return name + "$goasm" }

// TrampName is the C symbol of the trampoline of Go function name: a C
// identifier, so the Go side declares it as it declares runtime functions.
func TrampName(name string) string {
	h := fnv.New32a()
	h.Write([]byte(name))
	b := []byte("marmot_goasm_")
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' {
			b = append(b, c)
		} else {
			b = append(b, '_')
		}
	}
	return fmt.Sprintf("%s_%08x", b, h.Sum32())
}

// q quotes a symbol name for the assembler.
func q(name string) string { return "\"" + name + "\"" }

// elfReloc is one ELF relocation of a Go relocation: at field offset
// delta, of type name, with addend Go's add plus adj.
type elfReloc struct {
	delta int32
	name  string
	adj   int64
}

func elfRelocs(t uint16, siz uint8, amd64 bool) []elfReloc {
	if amd64 {
		switch t {
		case rADDR:
			if siz == 8 {
				return []elfReloc{{0, "R_X86_64_64", 0}}
			}
			return []elfReloc{{0, "R_X86_64_32", 0}}
		case rCALL, rPCREL:
			return []elfReloc{{0, "R_X86_64_PC32", -4}}
		case rGOTPCREL:
			return []elfReloc{{0, "R_X86_64_GOTPCREL", -4}}
		case rTLS_LE:
			return []elfReloc{{0, "R_X86_64_TPOFF32", 0}}
		case rTLS_IE:
			return []elfReloc{{0, "R_X86_64_GOTTPOFF", -4}}
		}
		return nil
	}
	lo12 := ""
	switch t {
	case rADDR:
		if siz == 8 {
			return []elfReloc{{0, "R_AARCH64_ABS64", 0}}
		}
		return []elfReloc{{0, "R_AARCH64_ABS32", 0}}
	case rCALLARM64:
		return []elfReloc{{0, "R_AARCH64_CALL26", 0}}
	case rARM64_GOTPCREL:
		return []elfReloc{{0, "R_AARCH64_ADR_GOT_PAGE", 0}, {4, "R_AARCH64_LD64_GOT_LO12_NC", 0}}
	case rADDRARM64:
		lo12 = "R_AARCH64_ADD_ABS_LO12_NC"
	case rARM64_PCREL_LDST8:
		lo12 = "R_AARCH64_LDST8_ABS_LO12_NC"
	case rARM64_PCREL_LDST16:
		lo12 = "R_AARCH64_LDST16_ABS_LO12_NC"
	case rARM64_PCREL_LDST32:
		lo12 = "R_AARCH64_LDST32_ABS_LO12_NC"
	case rARM64_PCREL_LDST64:
		lo12 = "R_AARCH64_LDST64_ABS_LO12_NC"
	default:
		return nil
	}
	return []elfReloc{{0, "R_AARCH64_ADR_PREL_PG_HI21", 0}, {4, lo12, 0}}
}

// label is the assembler name of symbol sym of object oi.
func (p *Package) label(oi int32, sym int32) string {
	o := p.objs[oi]
	if sym < 0 {
		return gSlot // the TLS load of g has no symbol
	}
	s := &o.syms[sym]
	name := o.name(sym)
	if s.def && s.abi == symABIStatic {
		return fmt.Sprintf("%s$%d", name, oi)
	}
	if !s.def {
		r, ok := p.defs[name]
		if !ok {
			if strings.HasPrefix(name, "runtime.morestack") {
				return morestack
			}
			return name // a Go variable of the package
		}
		s = &p.objs[r.obj].syms[r.sym]
	}
	if s.kind == kText {
		return bodyName(name)
	}
	return name
}

func log2(n uint32) int {
	k := 0
	for 1<<k < n {
		k++
	}
	return k
}

// EmitELF writes the package's assembly as assembler text for an ELF
// target: each symbol's bytes as the Go assembler made them, with a .reloc
// at each relocated field, then a trampoline per adapter and the support
// symbols. Every symbol must have passed classify.
func (p *Package) EmitELF(w *bufio.Writer, adapters []Adapter) error {
	amd64 := p.GOARCH == "amd64"
	textAlign, fill := uint32(16), ""
	if amd64 {
		textAlign, fill = 32, ", 0xcc"
	}
	for oi, o := range p.objs {
		for id := range o.syms {
			s := &o.syms[id]
			if !s.def || s.aux {
				continue
			}
			l := p.label(int32(oi), int32(id))
			align, typ, f := max(s.align, 1), "@object", ""
			switch s.kind {
			case kText:
				w.WriteString("\t.text\n")
				align, typ, f = max(align, textAlign), "@function", fill
			case kRodata:
				w.WriteString("\t.section .rodata,\"a\",@progbits\n")
			case kNoptrdata, kData:
				w.WriteString("\t.data\n")
			case kNoptrbss:
				w.WriteString("\t.bss\n")
			default:
				return fmt.Errorf("goasm: %s: %s: symbol kind %d", p.Path, o.name(int32(id)), s.kind)
			}
			fmt.Fprintf(w, "\t.p2align %d%s\n", log2(align), f)
			// Statics too: their names carry the package and the object index,
			// and a global keeps each relocation against its symbol.
			fmt.Fprintf(w, "\t.globl %s\n\t.hidden %s\n", q(l), q(l))
			fmt.Fprintf(w, "\t.type %s,%s\n%s:\n", q(l), typ, q(l))
			d := o.data(int32(id))
			at := 0
			for ri := s.relocLo; ri < s.relocHi; ri++ {
				r := &o.relocs[ri]
				if r.typ == rCALLIND {
					continue
				}
				er := elfRelocs(r.typ, r.siz, amd64)
				if er == nil {
					return fmt.Errorf("goasm: %s: relocation type %d", o.name(int32(id)), r.typ)
				}
				t := p.label(int32(oi), r.sym)
				for _, e := range er {
					off := int(r.off) + int(e.delta)
					writeBytes(w, d[at:off])
					at = off
					fmt.Fprintf(w, "\t.reloc ., %s, %s%+d\n", e.name, q(t), r.add+e.adj)
				}
			}
			writeBytes(w, d[at:])
			if n := int64(s.size) - int64(len(d)); s.kind != kText && n > 0 {
				fmt.Fprintf(w, "\t.zero %d\n", n)
			}
			fmt.Fprintf(w, "\t.size %s, .-%s\n", q(l), q(l))
		}
	}
	for _, a := range adapters {
		if _, ok := p.defs[a.Name]; !ok {
			return fmt.Errorf("goasm: %s: no TEXT symbol", a.Name)
		}
		if a.Frame%8 != 0 || a.Results > a.Frame || a.Frame > maxFrame {
			return fmt.Errorf("goasm: %s: frame %d results %d", a.Name, a.Frame, a.Results)
		}
		t := q(TrampName(a.Name))
		fmt.Fprintf(w, "\t.text\n\t.p2align 4\n\t.globl %s\n\t.hidden %s\n\t.type %s,@function\n%s:\n", t, t, t, t)
		if amd64 {
			trampAMD64(w, a)
		} else {
			trampARM64(w, a, q(fakeG), ":lo12:"+q(fakeG), q(bodyName(a.Name)))
		}
		fmt.Fprintf(w, "\t.size %s, .-%s\n", t, t)
	}
	fmt.Fprintf(w, "\t.section .bss.%[1]s,\"awG\",@nobits,%[1]s,comdat\n\t.p2align 6\n\t.globl %[1]s\n\t.hidden %[1]s\n\t.type %[1]s,@object\n%[1]s:\n\t.zero %[2]d\n\t.size %[1]s, %[2]d\n", fakeG, fakeGSize)
	if amd64 {
		fmt.Fprintf(w, "\t.section .tbss.%[1]s,\"awTG\",@nobits,%[1]s,comdat\n\t.p2align 3\n\t.globl %[1]s\n\t.hidden %[1]s\n\t.type %[1]s,@object\n%[1]s:\n\t.zero 8\n\t.size %[1]s, 8\n", gSlot)
	}
	trap := "ud2"
	if !amd64 {
		trap = "brk #0x1"
	}
	fmt.Fprintf(w, "\t.section .text.%[1]s,\"axG\",@progbits,%[1]s,comdat\n\t.globl %[1]s\n\t.hidden %[1]s\n\t.type %[1]s,@function\n%[1]s:\n\t%[2]s\n", morestack, trap)
	w.WriteString("\t.section .note.GNU-stack,\"\",@progbits\n")
	return w.Flush()
}

func writeBytes(w *bufio.Writer, b []byte) {
	const hex = "0123456789abcdef"
	for len(b) > 0 {
		n := min(len(b), 16)
		w.WriteString("\t.byte ")
		for i, c := range b[:n] {
			if i > 0 {
				w.WriteByte(',')
			}
			w.WriteString("0x")
			w.WriteByte(hex[c>>4])
			w.WriteByte(hex[c&15])
		}
		w.WriteByte('\n')
		b = b[n:]
	}
}

// trampAMD64: C ABI (rdi = the frame) to ABI0. The body may clobber every
// register but rsp, so the trampoline saves the C callee-saved registers
// and keeps the frame pointer in its own stack slot above the arguments.
// After six pushes and the return address rsp is 8 mod 16; S keeps that
// parity, so the body starts as after a call from a 16-aligned frame.
func trampAMD64(w *bufio.Writer, a Adapter) {
	S := (a.Frame+15)&^15 + 8
	w.WriteString("\tpushq %rbp\n\tmovq %rsp, %rbp\n\tpushq %rbx\n\tpushq %r12\n\tpushq %r13\n\tpushq %r14\n\tpushq %r15\n")
	fmt.Fprintf(w, "\tsubq $%d, %%rsp\n\tmovq %%rdi, %d(%%rsp)\n", S, S-8)
	copyAMD64(w, "%rdi", "%rsp", 0, a.Frame)
	fmt.Fprintf(w, "\tleaq %s(%%rip), %%rax\n\tmovq %%rax, %%fs:%s@tpoff\n", q(fakeG), q(gSlot))
	fmt.Fprintf(w, "\tcallq %s\n", q(bodyName(a.Name)))
	fmt.Fprintf(w, "\tmovq %d(%%rsp), %%rdi\n", S-8)
	copyAMD64(w, "%rsp", "%rdi", a.Results, a.Frame)
	fmt.Fprintf(w, "\taddq $%d, %%rsp\n", S)
	w.WriteString("\tpopq %r15\n\tpopq %r14\n\tpopq %r13\n\tpopq %r12\n\tpopq %rbx\n\tpopq %rbp\n\tretq\n")
}

// copyAMD64 copies bytes [lo, hi) from src to dst (multiples of 8)
// through rax, as a loop over rcx above 16 words.
func copyAMD64(w *bufio.Writer, src, dst string, lo, hi uint32) {
	if hi-lo > 128 {
		fmt.Fprintf(w, "\txorl %%ecx, %%ecx\n1:\n\tmovq %d(%s,%%rcx), %%rax\n\tmovq %%rax, %d(%s,%%rcx)\n\taddq $8, %%rcx\n\tcmpq $%d, %%rcx\n\tjb 1b\n", lo, src, lo, dst, hi-lo)
		return
	}
	for off := lo; off < hi; off += 8 {
		fmt.Fprintf(w, "\tmovq %d(%s), %%rax\n\tmovq %%rax, %d(%s)\n", off, src, off, dst)
	}
}

var arm64Saved = [...]string{"x19, x20", "x21, x22", "x23, x24", "x25, x26", "x27, x28", "d8, d9", "d10, d11", "d12, d13", "d14, d15"}

// trampARM64: C ABI (x0 = the frame) to ABI0. It saves x19-x28, d8-d15
// and the frame record, sets x28 (g) to the fake g, and passes the
// arguments at 8(sp): 0(sp) is the slot the callee may store its caller's
// LR in. The frame pointer lives in a slot above the arguments.
// page and pageoff are the fake g operands of adrp and add, body the
// callee, in the syntax of the object format.
func trampARM64(w *bufio.Writer, a Adapter, page, pageoff, body string) {
	S := (a.Frame + 16 + 15) &^ 15
	w.WriteString("\tstp x29, x30, [sp, #-160]!\n\tmov x29, sp\n")
	for i, r := range arm64Saved {
		fmt.Fprintf(w, "\tstp %s, [sp, #%d]\n", r, 16+16*i)
	}
	fmt.Fprintf(w, "\tsub sp, sp, #%d\n\tstr x0, [sp, #%d]\n", S, S-8)
	for off := uint32(0); off < a.Frame; off += 8 {
		fmt.Fprintf(w, "\tldr x9, [x0, #%d]\n\tstr x9, [sp, #%d]\n", off, off+8)
	}
	fmt.Fprintf(w, "\tadrp x28, %s\n\tadd x28, x28, %s\n\tbl %s\n", page, pageoff, body)
	fmt.Fprintf(w, "\tldr x0, [sp, #%d]\n", S-8)
	for off := a.Results; off < a.Frame; off += 8 {
		fmt.Fprintf(w, "\tldr x9, [sp, #%d]\n\tstr x9, [x0, #%d]\n", off+8, off)
	}
	fmt.Fprintf(w, "\tadd sp, sp, #%d\n", S)
	for i, r := range arm64Saved {
		fmt.Fprintf(w, "\tldp %s, [sp, #%d]\n", r, 16+16*i)
	}
	w.WriteString("\tldp x29, x30, [sp], #160\n\tret\n")
}
