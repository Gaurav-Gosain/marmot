package goasm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Tool is how to run the Go assembler for one target.
type Tool struct {
	Asm    string // the asm binary (GOROOT/pkg/tool/GOHOSTOS_GOHOSTARCH/asm)
	GOROOT string // for pkg/include
	GOOS   string
	GOARCH string
	Shared bool // position independent code (-buildmode=pie), as gc passes -shared
}

// Assemble runs the assembler on each .s file of package path, one object
// per file as go build does, and indexes the objects.
func (t Tool) Assemble(path string, sfiles []string) (*Package, error) {
	dir, err := os.MkdirTemp("", "goasm")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	objs := make([]*Object, 0, len(sfiles))
	for i, s := range sfiles {
		out := filepath.Join(dir, fmt.Sprintf("%d.o", i))
		args := []string{"-p", path, "-trimpath", filepath.Dir(s), "-I", filepath.Dir(s),
			"-I", filepath.Join(t.GOROOT, "pkg", "include"),
			"-D", "GOOS_" + t.GOOS, "-D", "GOARCH_" + t.GOARCH}
		env := append(os.Environ(), "GOOS="+t.GOOS, "GOARCH="+t.GOARCH, "GOROOT="+t.GOROOT)
		if t.GOARCH == "amd64" {
			args = append(args, "-D", "GOAMD64_v1")
			env = append(env, "GOAMD64=v1")
		}
		if t.Shared {
			args = append(args, "-shared")
		}
		cmd := exec.Command(t.Asm, append(args, "-o", out, s)...)
		cmd.Env = env
		if b, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("goasm: %s: %v: %s", filepath.Base(s), err, strings.TrimSpace(string(b)))
		}
		b, err := os.ReadFile(out)
		if err != nil {
			return nil, err
		}
		o, err := readObject(b)
		if err != nil {
			return nil, fmt.Errorf("goasm: %s: %v", filepath.Base(s), err)
		}
		objs = append(objs, o)
	}
	return newPackage(path, objs)
}

// Check classifies the package: nil when the importer takes every
// symbol, else an error that names the first symbol it refuses and why.
// goVar reports whether a name is a package-level Go variable.
func (p *Package) Check(goVar func(name string) bool) error {
	rows, first := p.classify(goVar)
	if first < 0 {
		return nil
	}
	r := rows[first]
	if r.sym < 0 {
		return fmt.Errorf("goasm: %s/%s: %v", p.GOOS, p.GOARCH, r.why)
	}
	o := p.objs[r.obj]
	msg := fmt.Sprintf("goasm: %s: %v", o.name(r.sym), r.why)
	if r.reloc >= 0 {
		if t := o.relocs[r.reloc].sym; t >= 0 {
			msg += " (" + o.name(t) + ")"
		}
	}
	return fmt.Errorf("%s", msg)
}

// TextArgs returns the argument frame size ($frame-args, ArgsUnknown when
// the TEXT line gives none) and the locals of the TEXT symbol name, and ok
// false when the package defines no such function.
func (p *Package) TextArgs(name string) (args, locals uint32, ok bool) {
	r, ok := p.defs[name]
	if !ok {
		return 0, 0, false
	}
	o := p.objs[r.obj]
	if o.syms[r.sym].kind != kText {
		return 0, 0, false
	}
	return o.frame(r.sym)
}
