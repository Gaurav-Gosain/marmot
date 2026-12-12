package loader

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"

	"github.com/Gaurav-Gosain/marmot/internal/goasm"
)

// Go assembly (MARMOT_GOASM=1, internal/goasm). A package outside the
// standard library whose .s files the importer takes has them assembled
// by the Go assembler and linked: each body-less Go declaration that a
// TEXT symbol implements gets a body that lays out the ABI0 argument
// frame and calls the symbol's trampoline. A package the importer refuses
// keeps today's handling (its pure Go files, or the link error).

func goasmOn() bool { return os.Getenv("MARMOT_GOASM") == "1" }

// goasmTool is the assembler of the current target, set by setup.
var goasmTool struct {
	sync.Mutex
	t goasm.Tool
}

type goasmToolT = goasm.Tool

func goasmSupported(goos, goarch string) bool { return goasm.Supported(goos, goarch) }

func setGoasmTarget(realRoot, goos, goarch string) {
	goasmTool.Lock()
	defer goasmTool.Unlock()
	goasmTool.t = goasm.Tool{
		Asm:    filepath.Join(realRoot, "pkg", "tool", runtime.GOOS+"_"+runtime.GOARCH, "asm"),
		GOROOT: realRoot, GOOS: goos, GOARCH: goarch,
	}
}

// goasmUnit is the imported assembly of one package: the adapters, the
// layout each body edit needs (by Go function name), and the assembler
// text the driver links. err says why the package keeps today's handling.
type goasmUnit struct {
	adapters []goasm.Adapter
	frames   map[string]goasmFrame
	text     []byte
	err      error
}

// goasmFrame is the padding of an ABI0 frame laid out as a Go struct:
// between the last argument and the first result, and at the end.
type goasmFrame struct{ resPad, tail int64 }

var goasmMemo sync.Map // key -> *goasmUnit

// goasmFor plans package p (types tpkg): nil when it has no assembly the
// importer would look at.
func goasmFor(p *packages.Package, tpkg *types.Package) *goasmUnit {
	if !goasmOn() || p.Module == nil || tpkg == nil {
		return nil
	}
	sfiles := goasmSwapSFiles(p.PkgPath) // slice 1b: the swapped files
	if sfiles == nil {
		for _, f := range p.OtherFiles {
			if strings.HasSuffix(f, ".s") {
				sfiles = append(sfiles, f)
			}
		}
	}
	if len(sfiles) == 0 || len(asmJumps(p)) > 0 {
		return nil
	}
	goasmTool.Lock()
	tool := goasmTool.t
	goasmTool.Unlock()
	if !goasm.Supported(tool.GOOS, tool.GOARCH) {
		return &goasmUnit{err: fmt.Errorf("%s/%s has no assembly importer (linux/amd64 and linux/arm64 only)", tool.GOOS, tool.GOARCH)}
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s %s %s %s\n", p.PkgPath, tool.Asm, tool.GOOS, tool.GOARCH)
	for _, s := range sfiles {
		b, err := os.ReadFile(s)
		if err != nil {
			return &goasmUnit{err: err}
		}
		fmt.Fprintf(h, "%s %x\n", s, sha256.Sum256(b))
	}
	key := string(h.Sum(nil))
	if u, ok := goasmMemo.Load(key); ok {
		return u.(*goasmUnit)
	}
	u := goasmPlan(p.PkgPath, tpkg, tool, sfiles)
	v, _ := goasmMemo.LoadOrStore(key, u)
	return v.(*goasmUnit)
}

func goasmPlan(path string, tpkg *types.Package, tool goasm.Tool, sfiles []string) *goasmUnit {
	pk, err := tool.Assemble(path, sfiles)
	if err != nil {
		return &goasmUnit{err: err}
	}
	// The assembly may refer to package-level variables of its package
	// (xxhash's primes): marmot emits every package global with external
	// linkage under gc's name, path.name.
	if err := pk.Check(goasmGoVar(tpkg)); err != nil {
		return &goasmUnit{err: err}
	}
	sizes := types.SizesFor("gc", tool.GOARCH)
	if sizes == nil {
		return &goasmUnit{err: fmt.Errorf("goasm: no sizes for %s", tool.GOARCH)}
	}
	u := &goasmUnit{frames: map[string]goasmFrame{}}
	scope := tpkg.Scope()
	for _, name := range scope.Names() {
		fn, ok := scope.Lookup(name).(*types.Func)
		if !ok {
			continue
		}
		full := path + "." + name
		args, locals, ok := pk.TextArgs(full)
		if !ok {
			continue
		}
		sig := fn.Type().(*types.Signature)
		if sig.TypeParams().Len() > 0 {
			return &goasmUnit{err: fmt.Errorf("goasm: %s: generic", full)}
		}
		off := int64(0)
		lay := func(t *types.Tuple) {
			for i := range t.Len() {
				v := t.At(i).Type()
				a := sizes.Alignof(v)
				off = (off+a-1)/a*a + sizes.Sizeof(v)
			}
		}
		lay(sig.Params())
		argsEnd := off
		resOff := (off + 7) &^ 7
		off = resOff
		lay(sig.Results())
		end := off
		total := (end + 7) &^ 7
		if sig.Results().Len() == 0 {
			resOff, end = argsEnd, argsEnd
		}
		if args == goasm.ArgsUnknown {
			// No size on the TEXT line (cpuid): the Go declaration gives it.
			if total+int64(locals) > goasm.MaxFrame {
				return &goasmUnit{err: fmt.Errorf("goasm: %s: frame larger than the stack guard", full)}
			}
		} else if int64(args) != total && int64(args) != end {
			return &goasmUnit{err: fmt.Errorf("goasm: %s: argument frame %d in assembly, %d in Go", full, args, total)}
		}
		if total > 1<<16 {
			return &goasmUnit{err: fmt.Errorf("goasm: %s: argument frame %d", full, total)}
		}
		u.adapters = append(u.adapters, goasm.Adapter{Name: full, Frame: uint32(total), Results: uint32(min(resOff, total))})
		u.frames[name] = goasmFrame{resPad: resOff - argsEnd, tail: total - end}
	}
	if len(u.adapters) == 0 {
		return &goasmUnit{err: fmt.Errorf("goasm: %s: no Go declaration has an assembly body", path)}
	}
	var b bytes.Buffer
	w := bufio.NewWriter(&b)
	if err := pk.EmitELF(w, u.adapters); err != nil {
		return &goasmUnit{err: err}
	}
	u.text = b.Bytes()
	return u
}

// goasmEdits gives the body-less declarations of f that u implements a
// body on one line (the lines after it keep their numbers) and declares
// their trampolines at the end of the file.
func goasmEdits(p *packages.Package, f *ast.File, u *goasmUnit) ([]embedEditAt, error) {
	if u == nil || u.err != nil {
		return nil, nil
	}
	var src []byte
	var out []embedEditAt
	var decls strings.Builder
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body != nil || fd.Recv != nil {
			continue
		}
		fr, ok := u.frames[fd.Name.Name]
		if !ok {
			continue
		}
		if src == nil {
			var err error
			if src, err = readSource(p.Fset.File(f.Pos()).Name()); err != nil {
				return nil, err
			}
		}
		text := func(e ast.Expr) string {
			return string(src[p.Fset.Position(e.Pos()).Offset:p.Fset.Position(e.End()).Offset])
		}
		var params, fields, sets, vals, results, rets []string
		n := 0
		for _, fl := range fd.Type.Params.List {
			t, ft := text(fl.Type), text(fl.Type)
			if el, ok := fl.Type.(*ast.Ellipsis); ok {
				ft = "[]" + text(el.Elt)
			}
			for range max(len(fl.Names), 1) {
				params = append(params, fmt.Sprintf("p%d %s", n, t))
				fields = append(fields, fmt.Sprintf("p%d %s", n, ft))
				sets = append(sets, fmt.Sprintf("f.p%d", n))
				vals = append(vals, fmt.Sprintf("p%d", n))
				n++
			}
		}
		if fr.resPad > 0 {
			fields = append(fields, fmt.Sprintf("_ [%d]byte", fr.resPad))
		}
		n = 0
		if fd.Type.Results != nil {
			for _, fl := range fd.Type.Results.List {
				for range max(len(fl.Names), 1) {
					results = append(results, text(fl.Type))
					fields = append(fields, fmt.Sprintf("r%d %s", n, text(fl.Type)))
					rets = append(rets, fmt.Sprintf("f.r%d", n))
					n++
				}
			}
		}
		if fr.tail > 0 {
			fields = append(fields, fmt.Sprintf("_ [%d]byte", fr.tail))
		}
		st := "struct{ " + strings.Join(fields, "; ") + " }"
		tramp := "zz_marmot_goasm_" + fd.Name.Name
		var body strings.Builder
		fmt.Fprintf(&body, "func %s(%s) (%s) { var f %s; ", fd.Name.Name, strings.Join(params, ", "), strings.Join(results, ", "), st)
		if len(sets) > 0 {
			fmt.Fprintf(&body, "%s = %s; ", strings.Join(sets, ", "), strings.Join(vals, ", "))
		}
		fmt.Fprintf(&body, "%s(&f); ", tramp)
		if len(rets) > 0 {
			fmt.Fprintf(&body, "return %s ", strings.Join(rets, ", "))
		}
		body.WriteString("}")
		// The declaration gets a body: its //go:noescape becomes a comment
		// (the trampoline carries the contract), on the same line.
		if fd.Doc != nil {
			for _, c := range fd.Doc.List {
				if c.Text == "//go:noescape" {
					out = append(out, embedEditAt{pos: p.Fset.Position(c.Pos()).Offset, del: len(c.Text), text: "// goasm: noescape"})
				}
			}
		}
		pos := p.Fset.Position(fd.Type.Func).Offset
		out = append(out, embedEditAt{pos: pos, del: p.Fset.Position(fd.End()).Offset - pos, text: body.String()})
		fmt.Fprintf(&decls, "\n//go:noescape\n//go:linkname %s %s\nfunc %s(f *%s)\n", tramp, goasm.TrampName(p.PkgPath+"."+fd.Name.Name), tramp, st)
	}
	if decls.Len() > 0 {
		out = append(out, embedEditAt{pos: p.Fset.Position(f.End()).Offset, text: decls.String()})
	}
	return out, nil
}

// goasmTexts collects the assembler text of every package of all that
// the importer takes, by package path. It tells on stderr why it refuses
// the others: MARMOT_GOASM=1 asked for them.
func goasmTexts(all []*packages.Package) map[string][]byte {
	if !goasmOn() {
		return nil
	}
	out := map[string][]byte{}
	for _, p := range all {
		u := goasmFor(p, p.Types)
		switch {
		case u == nil:
		case u.err != nil:
			fmt.Fprintf(os.Stderr, "marmot: MARMOT_GOASM: %s: %v. marmot builds the package as without MARMOT_GOASM.\n", p.PkgPath, strings.TrimPrefix(u.err.Error(), "goasm: "))
		default:
			out[p.PkgPath] = u.text
		}
	}
	return out
}

// goasmHas reports whether the importer takes p's assembly.
func goasmHas(p *packages.Package, tpkg *types.Package) bool {
	u := goasmFor(p, tpkg)
	return u != nil && u.err == nil
}

// goasmGoVar reports whether name (path.v) is a package-level variable of
// tpkg.
func goasmGoVar(tpkg *types.Package) func(string) bool {
	return func(name string) bool {
		v, ok := strings.CutPrefix(name, tpkg.Path()+".")
		if !ok || strings.Contains(v, ".") {
			return false
		}
		_, ok = tpkg.Scope().Lookup(v).(*types.Var)
		return ok
	}
}
