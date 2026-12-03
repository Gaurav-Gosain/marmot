package codegen

import (
	"fmt"
	"go/ast"
	"go/types"
	"hash/fnv"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"golang.org/x/tools/go/ssa"
)

// wasmExportDirective records a //go:wasmexport line of a function: the
// export name, or "" for a line without exactly one name (gc's usage
// error).
type wasmExportDirective struct {
	name  string
	usage bool
}

// checkWasmDirectives reports what gc reports for the //go:wasmimport and
// //go:wasmexport directives of fn on wasm: a method, an import with a
// body, and parameter or result types outside gc's table
// (cmd/compile/internal/ssagen/abi.go, paramsToWasmFields): int32,
// uint32, int64, uint64, float32, float64, unsafe.Pointer, uintptr, bool,
// string (parameters only), and pointers to permitted element types. A
// usage error is reported on every target, as gc does.
func (m *moduleGen) checkWasmDirectives(fn *ssa.Function) bool {
	p := m.p
	ok := true
	report := func(format string, args ...any) {
		m.errorf(p.errorf(fn.Pos(), format, args...))
		ok = false
	}
	we, isExport := p.wasmExports[fn]
	if isExport && we.usage {
		report("usage: //go:wasmexport exportname")
		return false
	}
	if p.opts.GOARCH != "wasm" {
		return true
	}
	if _, imp := p.wasmImportLines[fn]; imp && len(fn.Blocks) > 0 {
		report("can only use //go:wasmimport with external func implementations")
	}
	if isExport && fn.Signature.Recv() != nil {
		// gc reports it at the receiver, where its method declaration
		// starts.
		pos := fn.Pos()
		if d, ok := fn.Syntax().(*ast.FuncDecl); ok && d.Recv != nil {
			pos = d.Recv.Pos()
		}
		m.errorf(p.errorf(pos, "cannot use //go:wasmexport on a method"))
		return false
	}
	check := func(pragma string) {
		qual := func(q *types.Package) string {
			if fn.Pkg != nil && q == fn.Pkg.Pkg {
				return ""
			}
			return q.Name()
		}
		sig := fn.Signature
		for v := range sig.Params().Variables() {
			if wasmFieldKind(v.Type(), true) == "" {
				report("%s: unsupported parameter type %s", pragma, types.TypeString(v.Type(), qual))
			}
		}
		if sig.Results().Len() > 1 {
			report("%s: too many return values", pragma)
			return
		}
		if sig.Results().Len() == 1 {
			if t := sig.Results().At(0).Type(); wasmFieldKind(t, false) == "" {
				report("%s: unsupported result type %s", pragma, types.TypeString(t, qual))
			}
		}
	}
	if _, imp := p.wasmImports[fn]; imp {
		check("go:wasmimport")
	}
	if isExport {
		check("go:wasmexport")
		if other := p.wasmExportFirst[we.name]; other != nil && other != fn {
			report("symbol %s redeclared", we.name)
		}
	}
	return ok
}

// wasmFieldKind classifies a wasm import or export parameter (param) or
// result type by gc's table: "i32", "i64", "f32", "f64", "ptr"
// (unsafe.Pointer, uintptr and pointers: an i32 address), "bool" (i32),
// "string" (two i32: pointer and length, parameters only), or "" when gc
// rejects it.
func wasmFieldKind(t types.Type, param bool) string {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch u.Kind() {
		case types.Int32, types.Uint32:
			return "i32"
		case types.Int64, types.Uint64:
			return "i64"
		case types.Float32:
			return "f32"
		case types.Float64:
			return "f64"
		case types.UnsafePointer, types.Uintptr:
			return "ptr"
		case types.Bool:
			return "bool"
		case types.String:
			if param {
				return "string"
			}
		}
	case *types.Pointer:
		if wasmElemAllowed(u.Elem()) {
			return "ptr"
		}
	}
	return ""
}

// wasmElemAllowed reports whether t may be passed in memory between the
// module and the host (gc's wasmElemTypeAllowed): fixed-size numbers and
// bool, arrays of them, and structs of them that embed
// structs.HostLayout (or have no fields).
func wasmElemAllowed(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch u.Kind() {
		case types.Int8, types.Uint8, types.Int16, types.Uint16, types.Int32, types.Uint32,
			types.Int64, types.Uint64, types.Float32, types.Float64, types.Bool:
			return true
		}
	case *types.Array:
		return wasmElemAllowed(u.Elem())
	case *types.Struct:
		if u.NumFields() == 0 {
			return true
		}
		host := false
		for f := range u.Fields() {
			if n, ok := types.Unalias(f.Type()).(*types.Named); ok && n.Obj().Name() == "HostLayout" &&
				n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "structs" {
				host = true
				continue
			}
			if !wasmElemAllowed(f.Type()) {
				return false
			}
		}
		return host
	}
	return false
}

// wasmExportSymbol is the link name of the export wrapper of name: a C-level
// name (no '.' or ':'), which the whole-program pass of -release keeps as a
// root, as it keeps every C symbol. A name with other characters gets a
// hash of it.
func wasmExportSymbol(name string) string {
	ok := name != ""
	for _, r := range name {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			ok = false
			break
		}
	}
	if ok {
		return "__marmot_wasmexport_" + name
	}
	h := fnv.New64a()
	h.Write([]byte(name))
	return fmt.Sprintf("__marmot_wasmexport_%016x", h.Sum64())
}

// wasmExportWrapper defines the export of fn (//go:wasmexport name): a
// function with wasm types, exported as name (wasm-export-name), that
// stores its arguments with Go types in a frame and calls the runtime's
// rt_wasm_export_call with a thunk and the frame. The runtime runs the
// thunk as Go code on a goroutine (the paused main goroutine in reactor
// mode, the goroutine that called the host in a host callback) and returns
// when it is done; the thunk calls fn with the frame's arguments and
// stores its result in the frame, where the wrapper reads it. Conversions
// follow gc (cmd/internal/obj/wasm, genWasmExportWrapper): uintptr is the
// zero-extended i32 address, bool is the low byte of the i32 not zero, a
// string is its pointer and length.
func (m *moduleGen) wasmExportWrapper(fn *ssa.Function, sym, name string) {
	params, ret := m.signature(fn)
	sig := fn.Signature
	fields := append([]string{}, params...)
	if ret != mlir.Void {
		fields = append(fields, ret)
	}
	if len(fields) == 0 {
		fields = []string{mlir.I8}
	}
	frame := "!llvm.struct<(" + strings.Join(fields, ", ") + ")>"
	thunk := sym + "$wasmthunk"
	n := 0
	tmp := func() string { n++; return fmt.Sprintf("%%e%d", n) }
	gep := func(b *strings.Builder, fr string, i int) string {
		r := tmp()
		fmt.Fprintf(b, "    %s = llvm.getelementptr %s[0, %d] : (!llvm.ptr) -> !llvm.ptr, %s\n", r, fr, i, frame)
		return r
	}

	// The thunk: arguments from the frame, the call, the result back.
	var t strings.Builder
	fmt.Fprintf(&t, "  llvm.func internal %s(%%fr: !llvm.ptr) {\n", mlir.Symbol(thunk))
	var args []string
	for i, pt := range params {
		a, v := gep(&t, "%fr", i), tmp()
		fmt.Fprintf(&t, "    %s = llvm.load %s : !llvm.ptr -> %s\n", v, a, pt)
		args = append(args, v)
	}
	call := fmt.Sprintf("llvm.call %s(%s) : (%s) -> %s", mlir.Symbol(sym), strings.Join(args, ", "), strings.Join(params, ", "), orVoid(ret))
	if ret == mlir.Void {
		fmt.Fprintf(&t, "    %s\n", call)
	} else {
		r := tmp()
		fmt.Fprintf(&t, "    %s = %s\n", r, call)
		a := gep(&t, "%fr", len(params))
		fmt.Fprintf(&t, "    llvm.store %s, %s : %s, !llvm.ptr\n", r, a, ret)
	}
	t.WriteString("    llvm.return\n  }\n")

	// The export.
	var wparams []string
	var b strings.Builder
	var body strings.Builder
	n0 := 0
	arg := func(wt string) string {
		a := fmt.Sprintf("%%a%d", n0)
		n0++
		wparams = append(wparams, a+": "+wt)
		return a
	}
	one := tmp()
	fr := tmp()
	fmt.Fprintf(&body, "    %s = llvm.mlir.constant(1 : i64) : i64\n", one)
	fmt.Fprintf(&body, "    %s = llvm.alloca %s x %s {alignment = 8 : i64} : (i64) -> !llvm.ptr\n", fr, one, frame)
	i := 0
	for v := range sig.Params().Variables() {
		pt := params[i]
		var val string
		switch wasmFieldKind(v.Type(), true) {
		case "bool":
			a := arg(mlir.I32)
			lo, z, c := tmp(), tmp(), tmp()
			fmt.Fprintf(&body, "    %s = llvm.trunc %s : i32 to i8\n    %s = llvm.mlir.constant(0 : i8) : i8\n    %s = llvm.icmp \"ne\" %s, %s : i8\n", lo, a, z, c, lo, z)
			val = c
		case "string":
			ptr, l := arg(mlir.I32), arg(mlir.I32)
			pp, l64, u, s1, s2 := tmp(), tmp(), tmp(), tmp(), tmp()
			fmt.Fprintf(&body, "    %s = llvm.inttoptr %s : i32 to %s\n", pp, ptr, tP)
			fmt.Fprintf(&body, "    %s = llvm.zext %s : i32 to i64\n", l64, l)
			fmt.Fprintf(&body, "    %s = llvm.mlir.undef : %s\n", u, pt)
			fmt.Fprintf(&body, "    %s = llvm.insertvalue %s, %s[0] : %s\n", s1, pp, u, pt)
			fmt.Fprintf(&body, "    %s = llvm.insertvalue %s, %s[1] : %s\n", s2, l64, s1, pt)
			val = s2
		case "ptr":
			if pt == mlir.I64 { // uintptr
				a := arg(mlir.I32)
				val = tmp()
				fmt.Fprintf(&body, "    %s = llvm.zext %s : i32 to i64\n", val, a)
			} else {
				val = arg(pt)
			}
		default:
			val = arg(pt)
		}
		a := gep(&body, fr, i)
		fmt.Fprintf(&body, "    llvm.store %s, %s : %s, !llvm.ptr\n", val, a, pt)
		i++
	}
	th := tmp()
	fmt.Fprintf(&body, "    %s = llvm.mlir.addressof %s : !llvm.ptr\n", th, mlir.Symbol(thunk))
	fmt.Fprintf(&body, "    llvm.call @rt_wasm_export_call(%s, %s) : (!llvm.ptr, !llvm.ptr) -> ()\n", th, fr)
	wret := ""
	if ret == mlir.Void {
		body.WriteString("    llvm.return\n")
	} else {
		res := sig.Results().At(0).Type()
		a, v := gep(&body, fr, len(params)), tmp()
		fmt.Fprintf(&body, "    %s = llvm.load %s : !llvm.ptr -> %s\n", v, a, ret)
		switch k := wasmFieldKind(res, false); {
		case k == "bool":
			wret = mlir.I32
			r := tmp()
			fmt.Fprintf(&body, "    %s = llvm.zext %s : i1 to i32\n", r, v)
			v = r
		case k == "ptr" && ret == mlir.I64: // uintptr
			wret = mlir.I32
			r := tmp()
			fmt.Fprintf(&body, "    %s = llvm.trunc %s : i64 to i32\n", r, v)
			v = r
		default:
			wret = ret
		}
		fmt.Fprintf(&body, "    llvm.return %s : %s\n", v, wret)
	}
	fmt.Fprintf(&b, "  llvm.func %s(%s)", mlir.Symbol(wasmExportSymbol(name)), strings.Join(wparams, ", "))
	if wret != "" {
		b.WriteString(" -> " + wret)
	}
	fmt.Fprintf(&b, " attributes {passthrough = [[\"wasm-export-name\", %q]]} {\n", name)
	b.WriteString(body.String())
	b.WriteString("  }\n")
	m.defs.WriteString(t.String())
	m.defs.WriteString(b.String())
	m.declareRaw("rt_wasm_export_call", []string{"!llvm.ptr", "!llvm.ptr"}, "", "")
}
