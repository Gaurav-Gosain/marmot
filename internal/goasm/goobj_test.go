package goasm

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const amd64Src = "#include \"textflag.h\"\n" +
	"DATA ·tab+0(SB)/8, $1\n" +
	"GLOBL ·tab(SB), RODATA, $8\n" +
	"TEXT ·leaf(SB), NOSPLIT, $0-24\n" +
	"\tMOVQ a+0(FP), AX\n" +
	"\tADDQ ·tab(SB), AX\n" +
	"\tMOVQ AX, ret+16(FP)\n" +
	"\tRET\n" +
	"TEXT ·big(SB), $100000-8\n" +
	"\tCALL runtime·memmove(SB)\n" +
	"\tRET\n"

const arm64Src = "#include \"textflag.h\"\n" +
	"DATA ·tab+0(SB)/8, $1\n" +
	"GLOBL ·tab(SB), RODATA, $8\n" +
	"TEXT ·leaf(SB), NOSPLIT, $0-24\n" +
	"\tMOVD a+0(FP), R0\n" +
	"\tMOVD $·tab(SB), R1\n" +
	"\tMOVD (R1), R1\n" +
	"\tADD R1, R0\n" +
	"\tMOVD R0, ret+16(FP)\n" +
	"\tRET\n" +
	"TEXT ·big(SB), $100000-8\n" +
	"\tCALL runtime·memmove(SB)\n" +
	"\tRET\n"

func goEnv(t testing.TB, k string) string {
	out, err := exec.Command("go", "env", k).Output()
	if err != nil {
		t.Skipf("go env %s: %v", k, err)
	}
	return strings.TrimSpace(string(out))
}

// assemble runs go tool asm on src for goarch and returns the object.
func assemble(t testing.TB, goarch, src string) []byte {
	t.Helper()
	dir := t.TempDir()
	s := filepath.Join(dir, "x.s")
	o := filepath.Join(dir, "x.o")
	if err := os.WriteFile(s, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	inc := filepath.Join(goEnv(t, "GOROOT"), "pkg", "include")
	cmd := exec.Command("go", "tool", "asm", "-p", "example.com/p", "-trimpath", dir, "-I", inc,
		"-D", "GOOS_linux", "-D", "GOARCH_"+goarch, "-o", o, s)
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+goarch)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go tool asm: %v\n%s", err, out)
	}
	b, err := os.ReadFile(o)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func lookup(o *Object, name string) int32 {
	for i := range o.syms {
		if o.syms[i].def && o.name(int32(i)) == name {
			return int32(i)
		}
	}
	return -1
}

func relocTargets(o *Object, id int32) map[string]uint16 {
	m := map[string]uint16{}
	s := o.syms[id]
	for _, r := range o.relocs[s.relocLo:s.relocHi] {
		if r.sym >= 0 {
			m[o.name(r.sym)] = r.typ
		}
	}
	return m
}

func TestReadObject(t *testing.T) {
	for _, c := range []struct {
		arch, src string
		tab, call uint16
	}{
		{"amd64", amd64Src, rPCREL, rCALL},
		{"arm64", arm64Src, rADDRARM64, rCALLARM64},
	} {
		t.Run(c.arch, func(t *testing.T) {
			o, err := readObject(assemble(t, c.arch, c.src))
			if err != nil {
				t.Fatal(err)
			}
			if o.goos != "linux" || o.goarch != c.arch {
				t.Errorf("header %s/%s", o.goos, o.goarch)
			}
			if o.flags&objFlagFromAssembly == 0 {
				t.Errorf("flags %#x lack FromAssembly", o.flags)
			}
			tab := lookup(o, "example.com/p.tab")
			if tab < 0 {
				t.Fatal("no tab")
			}
			if d := o.data(tab); len(d) != 8 || d[0] != 1 {
				t.Errorf("tab data %x", d)
			}
			leaf := lookup(o, "example.com/p.leaf")
			big := lookup(o, "example.com/p.big")
			if leaf < 0 || big < 0 {
				t.Fatal("no TEXT symbols")
			}
			if o.syms[leaf].flag&symFlagNoSplit == 0 || o.syms[big].flag&symFlagNoSplit != 0 {
				t.Errorf("NOSPLIT flags leaf %#x big %#x", o.syms[leaf].flag, o.syms[big].flag)
			}
			if a, l, ok := o.frame(leaf); !ok || a != 24 || l != 0 {
				t.Errorf("leaf frame %d %d %v", a, l, ok)
			}
			// On amd64 the assembler adds the frame pointer slot to the locals.
			if a, l, ok := o.frame(big); !ok || a != 8 || (l != 100000 && !(c.arch == "amd64" && l == 100008)) {
				t.Errorf("big frame %d %d %v", a, l, ok)
			}
			if got := relocTargets(o, leaf)["example.com/p.tab"]; got != c.tab {
				t.Errorf("leaf reloc to tab: type %d (%s), want %d", got, relocNames[got], c.tab)
			}
			if got := relocTargets(o, big)["runtime.memmove"]; got != c.call {
				t.Errorf("big reloc to memmove: type %d, want %d", got, c.call)
			}
			if len(o.data(leaf)) == 0 {
				t.Error("leaf has no code")
			}
		})
	}
}

// TestVersionMismatch is the catcher for a Go upgrade: an object from
// another release is an error (the package falls back), not a crash.
func TestVersionMismatch(t *testing.T) {
	b := assemble(t, "amd64", amd64Src)
	nl := bytes.IndexByte(b, '\n')
	f := strings.Fields(string(b[:nl]))
	for _, v := range []string{"go1.26.3", "go1.28", "go1.270", "devel"} {
		g := append([]string{}, f...)
		g[4] = v
		nb := append([]byte(strings.Join(g, " ")), b[nl:]...)
		if _, err := readObject(nb); err == nil || !strings.Contains(err.Error(), "reader follows") {
			t.Errorf("version %s: err %v", v, err)
		}
	}
	// A wrong magic behind a matching header is refused too.
	m := bytes.Clone(b)
	i := bytes.Index(m, []byte(objMagic))
	m[i+3] = 'X'
	if _, err := readObject(m); err == nil {
		t.Error("wrong magic read without error")
	}
}

// TestTruncated reads every prefix of a real object: each is an error or
// a valid object, never a panic.
func TestTruncated(t *testing.T) {
	b := assemble(t, "arm64", arm64Src)
	for n := range len(b) {
		readObject(b[:n])
	}
}

func FuzzReadObject(f *testing.F) {
	f.Add(assemble(f, "amd64", amd64Src))
	f.Add(assemble(f, "arm64", arm64Src))
	f.Fuzz(func(t *testing.T, b []byte) {
		o, err := readObject(b)
		if err != nil {
			return
		}
		for i := range o.syms {
			o.name(int32(i))
			if o.syms[i].def {
				o.data(int32(i))
				o.frame(int32(i))
			}
		}
	})
}

// TestRelocTypes checks relocNames against objabi in GOROOT: the numbers
// are positions in one iota block starting at 1.
func TestRelocTypes(t *testing.T) {
	path := filepath.Join(goEnv(t, "GOROOT"), "src", "cmd", "internal", "objabi", "reloctype.go")
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	pos := map[string]int{}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST || len(g.Specs) == 0 {
			continue
		}
		first := g.Specs[0].(*ast.ValueSpec)
		if len(first.Names) == 0 || first.Names[0].Name != "R_ADDR" {
			continue
		}
		for i, s := range g.Specs {
			v := s.(*ast.ValueSpec)
			if strings.HasPrefix(v.Names[0].Name, "R_WEAK") {
				continue // a flag bit above the types (R_WEAK = -1 << 15) and its combinations
			}
			if i > 0 && len(v.Values) != 0 {
				t.Fatalf("reloctype.go: %s has an explicit value; the iota check is stale", v.Names[0].Name)
			}
			pos[v.Names[0].Name] = i + 1
		}
	}
	if len(pos) == 0 {
		t.Fatal("reloctype.go: no R_ADDR const block")
	}
	for n, name := range relocNames {
		if pos[name] != int(n) {
			t.Errorf("%s = %d here, %d in GOROOT", name, n, pos[name])
		}
	}
}

// TestBuiltins checks the builtin table against GOROOT's builtinlist.go.
func TestBuiltins(t *testing.T) {
	path := filepath.Join(goEnv(t, "GOROOT"), "src", "cmd", "internal", "goobj", "builtinlist.go")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, l := range strings.Split(string(src), "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "{\"") {
			want = append(want, l)
		}
	}
	if len(want) != len(builtins) {
		t.Fatalf("%d builtins here, %d in GOROOT", len(builtins), len(want))
	}
	for i, b := range builtins {
		if got := fmt.Sprintf("{%q, %d},", b.name, b.abi); got != want[i] {
			t.Errorf("builtin %d: %s here, %s in GOROOT", i, got, want[i])
		}
	}
}
