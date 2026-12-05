package driver

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// MARMOT_CLANG_FREE=1: the steps that use clang only as a driver (the link, the link
// template of ld.go, the two assembly files, the -print queries and the RELR probe) run
// marmot-backend's in-process clang driver and assembler (a MARMOT_LINK_TOOLS build) in place
// of the clang program. The in-process driver takes the clang program's path as its own, so
// for the same arguments it prints and runs the same jobs. C compiles still need the clang
// program. Off by default while the identity runs compare the two.

// clangFree reports MARMOT_CLANG_FREE=1.
func clangFree() bool { return os.Getenv("MARMOT_CLANG_FREE") == "1" }

// clangCmd runs clang's driver with clang's arguments: the clang program, or marmot-backend
// acting as it.
type clangCmd struct {
	prog  string   // the program to run
	pre   []string // its arguments before clang's
	clang string   // the clang program's path
}

// linkClang is the clang command of link, assembly and query steps for the marmot root. A
// root without marmot-backend (a test's empty root) keeps the clang program.
func linkClang(root string) clangCmd {
	c := llvmTool("clang")
	if clangFree() {
		b := filepath.Join(root, "build", "bin", "marmot-backend")
		if _, err := os.Stat(b); err == nil {
			return clangCmd{prog: b, pre: []string{"clang", c}, clang: c}
		}
	}
	return clangCmd{prog: c, clang: c}
}

// args is the argument list of the program for clang's arguments a.
func (c clangCmd) args(a ...string) []string {
	return append(append([]string{}, c.pre...), a...)
}

// command is the command that runs clang's arguments a.
func (c clangCmd) command(a ...string) *exec.Cmd {
	return exec.Command(c.prog, c.args(a...)...)
}

// sign writes what the jobs of c depend on to a cache key: the clang program, and with the
// in-process driver also marmot-backend, whose driver code makes the jobs.
func (c clangCmd) sign(h interface{ Write([]byte) (int, error) }) {
	fileSig(h, c.clang)
	if c.prog != c.clang {
		fmt.Fprintf(h, "in-process driver\n")
		fileSig(h, c.prog)
	}
}

// relrProbeAsm is relrProbe as assembly, for the in-process driver, which has no C compiler.
func relrProbeAsm() string {
	if runtime.GOARCH == "arm64" {
		return "\t.data\n\t.p2align 3\n\t.globl p\np:\n\t.xword x\n\t.xword x+4\n\t.xword x+8\n\t.xword x+12\n" +
			"\t.local x\n\t.comm x,16,4\n\t.text\n\t.globl main\n\t.type main,@function\nmain:\n" +
			"\tadrp x8, p\n\tldr x8, [x8, :lo12:p]\n\tldr w0, [x8]\n\tret\n" +
			"\t.section .note.GNU-stack,\"\",@progbits\n"
	}
	return "\t.data\n\t.p2align 3\n\t.globl p\np:\n\t.quad x\n\t.quad x+4\n\t.quad x+8\n\t.quad x+12\n" +
		"\t.local x\n\t.comm x,16,4\n\t.text\n\t.globl main\n\t.type main,@function\nmain:\n" +
		"\tmovq p(%rip), %rax\n\tmovl (%rax), %eax\n\tret\n" +
		"\t.section .note.GNU-stack,\"\",@progbits\n"
}
