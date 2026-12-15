package mgo

import (
	"encoding/binary"
	"fmt"
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

// Kernels. A top-level kernel func is a function that runs once per GPU
// thread:
//
//	kernel func saxpy(t gpu.Thread, a float32, x, y []float32) {
//		i := t.Global.X
//		if i < uint32(len(y)) {
//			y[i] = a*x[i] + y[i]
//		}
//	}
//
// The lowering drops the word kernel and declares the kernel's typed
// launcher after the func, on the same line:
//
//	var _mgoK_saxpy = _mgoG.NewKernel3(saxpy, &_mgoG.Info{...})
//
// The type pass checks the body against the kernel subset and gives its
// WGSL (wgsl.go), which goes into the Info. A call gpu.Launch(saxpy, grid,
// block, args...) of a kernel of the same package becomes
// _mgoK_saxpy.Launch(grid, block, args...), and gpu.LaunchOn(dev, saxpy,
// ...) becomes _mgoK_saxpy.LaunchOn(dev, ...), so the arguments are checked
// against the kernel's parameters and the launch uses the shader where
// the device runs WGSL. Under gc and on the CPU device the launch calls the
// Go function once per thread.

// sharedMarker labels a shared var declaration in the marked text.
const sharedMarker = "mgoShared_:"

// CodeBarrier is the code of a t.Barrier() that not every thread of the
// block reaches: WGSL requires it in uniform control flow.
const CodeBarrier = "M0422"

// kernelPrefix starts the Call of a kernel Site: "kernel NAME".
const kernelPrefix = "kernel "

// gpuName is the name the lowering imports package gpu as.
const gpuName = "_mgoG"

// maxKernelParams is the largest number of parameters after the Thread:
// package gpu has the launchers Kernel0 to Kernel8.
const maxKernelParams = 8

type kernelDecl struct {
	name string
	n    int // parameters after the Thread
	kw   int // offset of the word kernel
	fn   int // offset of func
	end  int // offset after the closing brace
}

// launchSite is a gpu.Launch(NAME, ...) call: the text from gpu to the
// second argument becomes NAME's launcher.
type launchSite struct {
	start, end int
	name       string
	// on is set for gpu.LaunchOn(dev, NAME, ...): start and end cover
	// gpu.LaunchOn(, and the kernel argument is drop0 to drop1.
	on           bool
	drop0, drop1 int
}

// sharedVar lowers shared var NAME TYPE, a statement of a kernel's body,
// to NAME := _mgoG.Shared[TYPE](THREAD, K): a pointer to the block's
// variable, which indexes like the array.
func (l *lowered) sharedVar(x *ast.LabeledStmt, stack []ast.Node, off func(token.Pos) int) ErrorList {
	at := off(x.Label.Pos())
	fail := func(msg string) ErrorList { return ErrorList{l.m.errAt(at, CodeKernel, msg)} }
	var fd *ast.FuncDecl
	if len(stack) >= 3 {
		fd, _ = stack[len(stack)-3].(*ast.FuncDecl)
	}
	isKernel := false
	for _, k := range l.m.kernels {
		isKernel = isKernel || fd != nil && k == off(fd.Type.Func)
	}
	if !isKernel {
		return fail("a kernel declares shared var in its body, outside if and for")
	}
	ds, ok := x.Stmt.(*ast.DeclStmt)
	gd, _ := ds.Decl.(*ast.GenDecl)
	if !ok || gd == nil || gd.Lparen.IsValid() || len(gd.Specs) != 1 {
		return fail("a kernel declares one shared variable in each shared var")
	}
	vs := gd.Specs[0].(*ast.ValueSpec)
	if len(vs.Names) != 1 || len(vs.Values) != 0 {
		return fail("a kernel declares one shared variable in each shared var, without a value")
	}
	if at, ok := vs.Type.(*ast.ArrayType); !ok || at.Len == nil {
		return fail("a shared variable is an array, as in shared var tile [256]float32")
	}
	ps := fd.Type.Params.List
	if len(ps) == 0 || len(ps[0].Names) == 0 || ps[0].Names[0].Name == "_" {
		return fail("a kernel with shared var names its gpu.Thread parameter")
	}
	k := l.nshared // the shared variables of the file, numbered in order
	l.nshared++
	name := vs.Names[0].Name
	l.edits = append(l.edits,
		edit{at, off(vs.Type.Pos()), name + " := " + gpuName + ".Shared["},
		edit{off(vs.Type.End()), off(vs.Type.End()), fmt.Sprintf("](%s, %d)", ps[0].Names[0].Name, k)})
	return nil
}

// kernelScan finds the kernel funcs and the gpu.Launch calls of a file.
func (l *lowered) kernelScan(af *ast.File, tf *token.File, off func(token.Pos) int) ErrorList {
	var errs ErrorList
	isKernel := map[int]bool{}
	for _, k := range l.m.kernels {
		isKernel[k] = true
	}
	for _, d := range af.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || !isKernel[off(fd.Type.Func)] {
			continue
		}
		at := off(fd.Type.Func)
		if fd.Recv != nil || fd.Body == nil {
			errs = append(errs, l.m.errAt(at, CodeKernel, "a kernel is a top-level func with a body"))
			continue
		}
		n := -1 // the Thread
		for _, f := range fd.Type.Params.List {
			n += max(1, len(f.Names))
		}
		if n > maxKernelParams {
			errs = append(errs, l.m.errAt(at, CodeKernel, fmt.Sprintf("a kernel takes at most %d parameters after its gpu.Thread", maxKernelParams)))
			continue
		}
		kw := strings.LastIndex(string(l.file.Src[:at]), "kernel")
		l.kernels = append(l.kernels, kernelDecl{name: fd.Name.Name, n: max(n, 0), kw: kw, fn: at, end: off(fd.Body.Rbrace) + 1})
	}
	gpuLocal := ""
	for _, im := range af.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); p == GPUPath {
			gpuLocal = "gpu"
			if im.Name != nil {
				gpuLocal = im.Name.Name
			}
		}
	}
	if gpuLocal == "" || gpuLocal == "_" || gpuLocal == "." {
		return errs
	}
	ast.Inspect(af, func(nd ast.Node) bool {
		c, ok := nd.(*ast.CallExpr)
		if !ok || len(c.Args) < 3 || c.Ellipsis.IsValid() {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Launch" && sel.Sel.Name != "LaunchOn" {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); !ok || x.Name != gpuLocal {
			return true
		}
		if sel.Sel.Name == "Launch" {
			if k, ok := c.Args[0].(*ast.Ident); ok {
				l.launches = append(l.launches, launchSite{start: off(c.Fun.Pos()), end: off(c.Args[1].Pos()), name: k.Name})
			}
			return true
		}
		if k, ok := c.Args[1].(*ast.Ident); ok && len(c.Args) >= 4 {
			l.launches = append(l.launches, launchSite{start: off(c.Fun.Pos()), end: off(c.Args[0].Pos()), name: k.Name,
				on: true, drop0: off(c.Args[1].Pos()), drop1: off(c.Args[2].Pos())})
		}
		return true
	})
	return errs
}

// launchEdits rewrites the gpu.Launch calls of the kernels in names.
func (l *lowered) launchEdits(names map[string]bool) []edit {
	var eds []edit
	for _, s := range l.launches {
		switch {
		case !names[s.name]:
		case s.on:
			eds = append(eds, edit{s.start, s.end, "_mgoK_" + s.name + ".LaunchOn("}, edit{s.drop0, s.drop1, ""})
		default:
			eds = append(eds, edit{s.start, s.end, "_mgoK_" + s.name + ".Launch("})
		}
	}
	return eds
}

// kernelSites asks the type pass for each kernel's WGSL.
func (l *lowered) kernelSites() []Site {
	var s []Site
	for _, k := range l.kernels {
		line, col := l.m.pos(k.fn)
		s = append(s, Site{File: l.file.Name, Line: line, Col: col, Call: kernelPrefix + k.name})
	}
	return s
}

// kernelEdits declares the launcher of each kernel. In the type pass the
// launcher has no Info.
func (l *lowered) kernelEdits(info map[Site]Result, typePass bool) ([]edit, ErrorList) {
	if len(l.kernels) == 0 {
		return nil, nil
	}
	eds := []edit{{l.pkgEnd, l.pkgEnd, "; import " + gpuName + " " + strconv.Quote(GPUPath)}}
	sites := l.kernelSites()
	var errs ErrorList
	for i, k := range l.kernels {
		eds = append(eds, edit{k.kw, k.fn, ""})
		in := "nil"
		if !typePass {
			r := info[sites[i]].Kernel
			switch {
			case r == nil:
				// The type pass did not check the kernel: gc reports why.
				in = fmt.Sprintf("&%s.Info{Name: %q}", gpuName, k.name)
			case len(r.Errors) > 0:
				errs = append(errs, r.Errors...)
				continue
			default:
				in = infoLiteral(k.name, r)
			}
		}
		eds = append(eds, edit{k.end, k.end, fmt.Sprintf("; var _mgoK_%s = %s.NewKernel%d(%s, %s)", k.name, gpuName, k.n, k.name, in)})
	}
	return eds, errs
}

// infoLiteral is the Go text of a kernel's gpu.Info, on one line.
func infoLiteral(name string, r *KernelResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "&%s.Info{Name: %q, WGSL: %s, ", gpuName, name, strconv.Quote(r.WGSL))
	if r.MSL != "" {
		fmt.Fprintf(&b, "MSL: %s, ", strconv.Quote(r.MSL))
	}
	if len(r.SPIRV) > 0 {
		code := make([]byte, 4*len(r.SPIRV))
		for i, w := range r.SPIRV {
			binary.LittleEndian.PutUint32(code[4*i:], w)
		}
		fmt.Fprintf(&b, "SPIRV: %s, ", strconv.Quote(string(code)))
	}
	fmt.Fprintf(&b, "Params: []%s.Param{", gpuName)
	for i, p := range r.Params {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "{Binding: %d, Written: %t, Offset: %d, Len: %d}", p.Binding, p.Written, p.Offset, p.Len)
	}
	fmt.Fprintf(&b, "}, Uniform: %d, UniformSize: %d, Err: %d, One: %d", r.Uniform, r.UniformSize, r.Err, r.One)
	if len(r.Pos) > 0 {
		q := make([]string, len(r.Pos))
		for i, p := range r.Pos {
			q[i] = strconv.Quote(p)
		}
		b.WriteString(", Pos: []string{" + strings.Join(q, ", ") + "}")
	}
	if r.Shared {
		b.WriteString(", Shared: true")
	}
	b.WriteString("}")
	return b.String()
}
