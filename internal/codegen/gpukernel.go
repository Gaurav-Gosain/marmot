package codegen

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"golang.org/x/tools/go/ssa"
)

// Kernel funcs on CUDA (marmot build -gpu). marmot gen lowers a kernel func
// to a plain function f and a package variable that makes its kernel:
//
//	var _mgoK_f = _mgoG.NewKernel2(f, &_mgoG.Info{Name: "f", ..., Pos: []string{...}})
//
// In a -gpu build, codegen finds these calls and marks f with the attribute
// "marmot-gpu-kernel" (its value is the check table, below). Three marker
// calls in f tell the backend what the GPU version of f does
// (backend/lib/Driver/GpuKernel.cpp):
//
//	marmot_gpu_check(i32 id)        before each run time panic of f: the
//	                                GPU version records id in the fault
//	                                word and ends the thread
//	marmot_gpu_shared(p, size, k)   after the call of gpu.Shared: the GPU
//	                                version uses block shared memory
//	marmot_gpu_barrier()            after the call of Thread.Barrier: the
//	                                GPU version waits at the block barrier
//
// The host version of f drops the markers and is the f of a build without
// -gpu. A build without -gpu emits no attribute and no marker.
//
// The check table is Info.Pos as marmot gen wrote it (the WGSL checks, by
// position), then the positions of the other panics of f. A fault word k > 0
// is 1 + the index of the failed check in the table, on every device.

// gpuPkgPath is package gpu.
const gpuPkgPath = "github.com/Gaurav-Gosain/marmot/gpu"

// gpuKernel is a kernel func of a -gpu build.
type gpuKernel struct {
	name  string
	table []string                // the check positions: Info.Pos, then the others
	ids   map[string]int          // position -> 1 + index in table
	start map[token.Pos]token.Pos // SSA position of an index or division -> start of the expression
}

// findGPUKernels records the kernel funcs of the packages of the program
// (opts.GPU).
func (p *Program) findGPUKernels(pkgs []*ssa.Package, files map[*types.Package][]*ast.File) {
	eachKernel(pkgs, files, func(fn *ssa.Function, call *ast.CallExpr) {
		k := &gpuKernel{name: fn.Name(), ids: map[string]int{}, start: map[token.Pos]token.Pos{}}
		if !kernelInfo(call.Args[1], k) {
			return
		}
		for i, s := range k.table {
			if _, dup := k.ids[s]; !dup {
				k.ids[s] = i + 1
			}
		}
		if decl, ok := fn.Syntax().(*ast.FuncDecl); ok && decl.Body != nil {
			ast.Inspect(decl.Body, func(n ast.Node) bool {
				switch e := n.(type) {
				case *ast.IndexExpr:
					k.start[e.Lbrack] = e.Pos()
				case *ast.SliceExpr:
					k.start[e.Lbrack] = e.Pos()
				case *ast.BinaryExpr:
					k.start[e.OpPos] = e.Pos()
				}
				return true
			})
		}
		p.gpuKernels[fn] = k
		p.gpuDeviceClosure(fn)
	})
}

// eachKernel calls f for each kernel func of pkgs and the call that makes
// its kernel. It reads the syntax only: the driver has cleared the type
// checker's records of most packages by now. A call is
// NAME.NewKernelN(f, &NAME.Info{...}) where NAME imports package gpu in
// the file and f is a function of the package whose first parameter is a
// gpu.Thread.
func eachKernel(pkgs []*ssa.Package, files map[*types.Package][]*ast.File, f func(fn *ssa.Function, call *ast.CallExpr)) {
	for _, pkg := range pkgs {
		for _, file := range files[pkg.Pkg] {
			gpuNames := gpuImportNames(file)
			if len(gpuNames) == 0 {
				continue
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) != 2 {
					return true
				}
				fun := ast.Unparen(call.Fun)
				if ix, ok := fun.(*ast.IndexListExpr); ok {
					fun = ix.X
				} else if ix, ok := fun.(*ast.IndexExpr); ok {
					fun = ix.X
				}
				sel, ok := fun.(*ast.SelectorExpr)
				if !ok || !strings.HasPrefix(sel.Sel.Name, "NewKernel") {
					return true
				}
				if x, ok := sel.X.(*ast.Ident); !ok || !gpuNames[x.Name] {
					return true
				}
				id, ok := ast.Unparen(call.Args[0]).(*ast.Ident)
				if !ok {
					return true
				}
				fn := pkg.Func(id.Name)
				if fn == nil || len(fn.Params) == 0 || !isGPUThread(fn.Params[0].Type()) || len(fn.FreeVars) > 0 {
					return true
				}
				f(fn, call)
				return true
			})
		}
	}
}

// Kernel arithmetic is unfused on every device: each float operation of a
// kernel func rounds, so the CPU device gives the bits of CUDA, Vulkan,
// Metal and WebGPU, which never fuse a multiply and an add. On arm64 gc
// fuses (fma.go), and the Go spec allows both. findUnfused marks the kernel
// funcs and the functions of their package that they call, directly or
// not; the functions of package gpu never fuse (unfused), so the copies a
// -gpu build makes of them (gpuDeviceClosure) equal the package's own.
func (p *Program) findUnfused(pkgs []*ssa.Package, files map[*types.Package][]*ast.File) {
	eachKernel(pkgs, files, func(k *ssa.Function, _ *ast.CallExpr) {
		work := []*ssa.Function{k}
		p.noFuse[k] = true
		for len(work) > 0 {
			fn := work[len(work)-1]
			work = work[:len(work)-1]
			for _, anon := range fn.AnonFuncs {
				if !p.noFuse[anon] {
					p.noFuse[anon] = true
					work = append(work, anon)
				}
			}
			for _, b := range fn.Blocks {
				for _, in := range b.Instrs {
					c, ok := in.(ssa.CallInstruction)
					if !ok {
						continue
					}
					callee := c.Common().StaticCallee()
					if callee == nil || p.noFuse[callee] || len(callee.Blocks) == 0 || p.owner[callee] != k.Pkg {
						continue
					}
					p.noFuse[callee] = true
					work = append(work, callee)
				}
			}
		}
	})
}

// unfused reports whether fn keeps every float operation unfused: a kernel
// func or a function it calls (findUnfused), or a function of package gpu.
func (p *Program) unfused(fn *ssa.Function) bool {
	if p.noFuse[fn] {
		return true
	}
	o := fn
	if fn.Origin() != nil {
		o = fn.Origin()
	}
	for o.Parent() != nil {
		o = o.Parent()
	}
	return o.Pkg != nil && o.Pkg.Pkg.Path() == gpuPkgPath
}

// gpuDeviceMax bounds the functions of other packages one kernel takes
// along to the device: a kernel that calls into a large package stays on the
// CPU (the backend names the call that has no body).
const gpuDeviceMax = 256

// gpuDeviceClosure records the functions of package gpu that kernel k
// calls, directly or through functions of k's package or of gpu: the module
// of k's package emits a linkonce_odr copy of each (funcRef), so the backend
// has every body it compiles for the device. Package gpu exposes generic
// code, so its source is in the module key of every package that imports it
// (loader ModBase, genapi) and the copies stay right in cached modules. A
// call into any other package stays a call: in a separate build that package
// may come from export data, without bodies, and its source is not in the
// key. The backend then keeps the kernel on the CPU and names the call.
// Calls of gpu.Shared and Thread.Barrier stay out: their markers replace
// them on the device.
func (p *Program) gpuDeviceClosure(k *ssa.Function) {
	seen := map[*ssa.Function]bool{k: true}
	work := []*ssa.Function{k}
	for len(work) > 0 && len(seen) <= gpuDeviceMax {
		fn := work[len(work)-1]
		work = work[:len(work)-1]
		for _, b := range fn.Blocks {
			for _, in := range b.Instrs {
				c, ok := in.(ssa.CallInstruction)
				if !ok {
					continue
				}
				callee := c.Common().StaticCallee()
				if callee == nil || seen[callee] || len(callee.Blocks) == 0 || isGPUMarkerFunc(callee) {
					continue
				}
				owner := p.owner[callee]
				if owner != k.Pkg && (owner == nil || owner.Pkg.Path() != gpuPkgPath) {
					continue
				}
				seen[callee] = true
				if owner != k.Pkg {
					p.gpuDevice[callee] = k.Pkg
				}
				work = append(work, callee)
			}
		}
	}
}

// isGPUMarkerFunc reports whether fn is gpu.Shared or Thread.Barrier.
func isGPUMarkerFunc(fn *ssa.Function) bool {
	o := fn
	if fn.Origin() != nil {
		o = fn.Origin()
	}
	if o.Pkg == nil || o.Pkg.Pkg.Path() != gpuPkgPath {
		return false
	}
	return o.Name() == "Shared" && fn.Signature.Recv() == nil || o.Name() == "Barrier" && fn.Signature.Recv() != nil
}

// gpuImportNames returns the names file imports package gpu as: marmot gen
// adds _mgoG next to the program's own import.
func gpuImportNames(file *ast.File) map[string]bool {
	names := map[string]bool{}
	for _, im := range file.Imports {
		if path, _ := strconv.Unquote(im.Path.Value); path != gpuPkgPath {
			continue
		}
		if im.Name != nil {
			names[im.Name.Name] = true
		} else {
			names["gpu"] = true
		}
	}
	return names
}

// isGPUThread reports whether t is gpu.Thread.
func isGPUThread(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == gpuPkgPath && n.Obj().Name() == "Thread"
}

// kernelInfo reads Name and Pos of the &Info{...} literal that marmot gen
// writes. It reports false when x is not such a literal.
func kernelInfo(x ast.Expr, k *gpuKernel) bool {
	u, ok := ast.Unparen(x).(*ast.UnaryExpr)
	if !ok || u.Op != token.AND {
		return false
	}
	lit, ok := u.X.(*ast.CompositeLit)
	if !ok {
		return false
	}
	for _, e := range lit.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok {
			return false
		}
		key, _ := kv.Key.(*ast.Ident)
		if key == nil {
			continue
		}
		switch key.Name {
		case "Name":
			if s, ok := stringLit(kv.Value); ok {
				k.name = s
			}
		case "Pos":
			l, ok := kv.Value.(*ast.CompositeLit)
			if !ok {
				return false
			}
			for _, e := range l.Elts {
				s, ok := stringLit(e)
				if !ok {
					return false
				}
				k.table = append(k.table, s)
			}
		}
	}
	return true
}

func stringLit(x ast.Expr) (string, bool) {
	b, ok := x.(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(b.Value)
	return s, err == nil
}

// gpuTableMark stands for the check table in the attributes of a kernel
// func until its body is emitted: the body adds the positions of the panics
// that Info.Pos lacks (gpuTable).
const gpuTableMark = "marmot.gpu.table"

// gpuKernelPassthrough is the backend attribute of a kernel func, with the
// check table to come.
func (p *Program) gpuKernelPassthrough(fn *ssa.Function) []string {
	if p.gpuKernels[fn] == nil {
		return nil
	}
	return []string{fmt.Sprintf("[%q, %q]", "marmot-gpu-kernel", gpuTableMark)}
}

// gpuTable puts the check table in head, the text of a kernel func's
// definition line: the kernel's name, then the positions, separated by
// semicolons.
func (k *gpuKernel) gpuTable(head string) string {
	return strings.Replace(head, mlir.Quote(gpuTableMark), mlir.Quote(k.name+";"+strings.Join(k.table, ";")), 1)
}

// gpuCheck emits the marker of the run time panic that follows, in a kernel
// func: the id of its position in the check table.
func (f *funcGen) gpuCheck() {
	k := f.gpuKernel
	if k == nil {
		return
	}
	pos := token.NoPos
	if f.curInstr != nil {
		pos = f.curInstr.Pos()
	}
	if s, ok := k.start[pos]; ok {
		pos = s
	}
	at := "?"
	if pos.IsValid() {
		pp := f.m.p.prog.Fset.Position(pos)
		at = fmt.Sprintf("%s:%d:%d", filepath.Base(pp.Filename), pp.Line, pp.Column)
	}
	id, ok := k.ids[at]
	if !ok {
		k.table = append(k.table, at)
		id = len(k.table)
		k.ids[at] = id
	}
	f.m.declareRaw("marmot_gpu_check", []string{mlir.I32}, "", "")
	f.emit("llvm.call @marmot_gpu_check(%s) : (i32) -> ()", f.constInt(int64(id), mlir.I32))
}

// gpuMarker emits the marker of a call of gpu.Shared or Thread.Barrier in a
// kernel func, after the call: res is the call's result.
func (f *funcGen) gpuMarker(fn *ssa.Function, res string) string {
	if f.gpuKernel == nil {
		return res
	}
	o := fn
	if fn.Origin() != nil {
		o = fn.Origin()
	}
	if o.Pkg == nil || o.Pkg.Pkg.Path() != gpuPkgPath {
		return res
	}
	switch {
	case o.Name() == "Shared" && fn.Signature.Recv() == nil:
		et := fn.Signature.Results().At(0).Type().(*types.Pointer).Elem()
		size, align := f.m.p.opts.Sizes.Sizeof(et), f.m.p.opts.Sizes.Alignof(et)
		k := f.toInt64(f.value(f.curArgs[1]), f.curArgs[1].Type())
		pt := f.pty(res)
		f.m.declareRaw("marmot_gpu_shared", []string{pt, mlir.I64, mlir.I64, mlir.I64}, pt, "")
		return f.op("llvm.call @marmot_gpu_shared(%s, %s, %s, %s) : (%s, i64, i64, i64) -> %s",
			res, f.constInt(size, mlir.I64), f.constInt(align, mlir.I64), k, pt, pt)
	case o.Name() == "Barrier" && fn.Signature.Recv() != nil:
		f.m.declareRaw("marmot_gpu_barrier", nil, "", "")
		f.emit("llvm.call @marmot_gpu_barrier() : () -> ()")
	}
	return res
}
