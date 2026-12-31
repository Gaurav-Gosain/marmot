package codegen

import (
	"encoding/binary"
	"fmt"
	"go/token"
	"go/types"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"golang.org/x/tools/go/ssa"
)

// Type descriptors follow lib/src/runtime/type.go exactly.

const (
	kindBool = 1 + iota
	kindInt
	kindInt8
	kindInt16
	kindInt32
	kindInt64
	kindUint
	kindUint8
	kindUint16
	kindUint32
	kindUint64
	kindUintptr
	kindFloat32
	kindFloat64
	kindComplex64
	kindComplex128
	kindArray
	kindChan
	kindFunc
	kindInterface
	kindMap
	kindPointer
	kindSlice
	kindString
	kindStruct
	kindUnsafePointer
)

const (
	tflagNamed         = 1 << 0
	tflagComparable    = 1 << 1
	tflagRegularMemory = 1 << 2
	tflagDirectIface   = 1 << 3
)

// maxBitmapWords bounds the pointer bitmap size; larger types are scanned
// conservatively (gcdata nil).
const maxBitmapWords = 4096

var tHeader = mlir.Struct(mlir.I64, mlir.I64, mlir.Ptr, tString, mlir.Ptr, mlir.I8, mlir.I8, mlir.I8, mlir.I8, mlir.I32)

// typeStringHash is strHash of lib/src/reflect/typeof_marmot.go: reflect finds a descriptor by the
// hash of its string without reading the strings of the others.
func typeStringHash(s string) uint32 {
	const k = 0x9e3779b97f4a7c15
	h := uint64(len(s)) * k
	if len(s) < 8 {
		for i := range len(s) {
			h = (h ^ uint64(s[i])) * k
			h ^= h >> 32
		}
		return uint32(h)
	}
	b := []byte(s)
	for i := 0; i < len(s)-8; i += 8 {
		h = (h ^ binary.LittleEndian.Uint64(b[i:])) * k
		h ^= h >> 32
	}
	h = (h ^ binary.LittleEndian.Uint64(b[len(s)-8:])) * k
	return uint32(h ^ h>>32)
}

// typeSym returns the canonical descriptor symbol for t.
func (p *Program) typeSym(t types.Type) string {
	return "type:" + p.canonical(t)
}

// canonical is a unique, stable name for t used in symbols: full package
// paths, aliases resolved, local named types qualified by position.
func (p *Program) canonical(t types.Type) string {
	var b strings.Builder
	p.writeCanonical(&b, t)
	return b.String()
}

func (p *Program) writeCanonical(b *strings.Builder, t types.Type) {
	p.writeCanonicalG(b, t, nil)
}

// writeCanonicalG is writeCanonical; guard holds the local named types
// being written (self-referential local types).
func (p *Program) writeCanonicalG(b *strings.Builder, t types.Type, guard map[*types.Named]bool) {
	switch u := types.Unalias(t).(type) {
	case *types.Basic:
		if u.Kind() == types.UnsafePointer {
			b.WriteString("unsafe.Pointer")
		} else {
			b.WriteString(types.Typ[u.Kind()].Name()) // byte -> uint8, rune -> int32
		}
	case *types.Named:
		obj := u.Obj()
		if obj.Pkg() != nil {
			b.WriteString(obj.Pkg().Path())
			b.WriteByte('.')
		}
		b.WriteString(obj.Name())
		// Local types: declared in a function (or copied by x/tools for an
		// instantiation, with no parent scope).
		if obj.Pkg() != nil && obj.Parent() != obj.Pkg().Scope() && obj.Pkg().Scope().Lookup(obj.Name()) != obj && u.TypeArgs().Len() == 0 {
			pos := p.fset.Position(obj.Pos())
			fmt.Fprintf(b, "·%d.%d", pos.Line, pos.Column)
			// A local type of a generic function is a different type in
			// each instantiation (struct{ res T } with T = int or []string)
			// but keeps its name and position: add its structure.
			if !guard[u] {
				if guard == nil {
					guard = map[*types.Named]bool{}
				}
				guard[u] = true
				b.WriteByte('{')
				p.writeCanonicalG(b, u.Underlying(), guard)
				b.WriteByte('}')
				delete(guard, u)
			}
		}
		if ta := u.TypeArgs(); ta != nil && ta.Len() > 0 {
			b.WriteByte('[')
			for i := 0; i < ta.Len(); i++ {
				if i > 0 {
					b.WriteByte(',')
				}
				p.writeCanonicalG(b, ta.At(i), guard)
			}
			b.WriteByte(']')
		}
	case *types.Pointer:
		b.WriteByte('*')
		p.writeCanonicalG(b, u.Elem(), guard)
	case *types.Slice:
		b.WriteString("[]")
		p.writeCanonicalG(b, u.Elem(), guard)
	case *types.Array:
		fmt.Fprintf(b, "[%d]", u.Len())
		p.writeCanonicalG(b, u.Elem(), guard)
	case *types.Map:
		b.WriteString("map[")
		p.writeCanonicalG(b, u.Key(), guard)
		b.WriteByte(']')
		p.writeCanonicalG(b, u.Elem(), guard)
	case *types.Chan:
		switch u.Dir() {
		case types.SendRecv:
			b.WriteString("chan(")
		case types.SendOnly:
			b.WriteString("chan<-(")
		case types.RecvOnly:
			b.WriteString("<-chan(")
		}
		p.writeCanonicalG(b, u.Elem(), guard)
		b.WriteByte(')')
	case *types.Signature:
		b.WriteString("func(")
		for i := 0; i < u.Params().Len(); i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			if u.Variadic() && i == u.Params().Len()-1 {
				b.WriteString("...")
			}
			p.writeCanonicalG(b, u.Params().At(i).Type(), guard)
		}
		b.WriteString(")(")
		for i := 0; i < u.Results().Len(); i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			p.writeCanonicalG(b, u.Results().At(i).Type(), guard)
		}
		b.WriteByte(')')
	case *types.Interface:
		b.WriteString("interface{")
		for i, m := range sortedIfaceMethods(u) {
			if i > 0 {
				b.WriteByte(';')
			}
			b.WriteString(methodName(m))
			p.writeCanonicalG(b, m.Type(), guard)
		}
		b.WriteByte('}')
	case *types.Struct:
		b.WriteString("struct{")
		for i := 0; i < u.NumFields(); i++ {
			if i > 0 {
				b.WriteByte(';')
			}
			f := u.Field(i)
			if f.Embedded() {
				b.WriteString("~")
			}
			if !f.Exported() && f.Pkg() != nil {
				b.WriteString(f.Pkg().Path() + ".")
			}
			b.WriteString(f.Name())
			b.WriteByte(' ')
			p.writeCanonicalG(b, f.Type(), guard)
			if tag := u.Tag(i); tag != "" {
				b.WriteString(strconv.Quote(tag))
			}
		}
		b.WriteByte('}')
	case *types.Tuple:
		b.WriteByte('(')
		for i := 0; i < u.Len(); i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			p.writeCanonicalG(b, u.At(i).Type(), guard)
		}
		b.WriteByte(')')
	case *types.TypeParam:
		b.WriteString(u.Obj().Name())
	default:
		b.WriteString(t.String())
	}
}

// typeDesc returns a pointer to the descriptor of t.
func (f *funcGen) typeDesc(t types.Type) string {
	return f.addressOf(f.m.typeDescSym(t))
}

// typeDescSym makes the descriptor of t available and returns its symbol.
func (m *moduleGen) typeDescSym(t types.Type) string {
	t = types.Unalias(t)
	sym := m.p.typeSym(t)
	if m.defined[sym] {
		return sym
	}
	if owner := m.p.descOwner(t); owner != nil && (owner != m.pkg || m.laterPart) {
		// Defined by the module of its package (its first part, emitOwnTypes).
		if _, ok := m.decls[sym]; !ok {
			m.decls[sym] = fmt.Sprintf("  llvm.mlir.global external constant %s() {addr_space = 0 : i32} : !llvm.ptr\n", mlir.Symbol(sym))
		}
		return sym
	}
	if m.helpers != nil {
		// Defined by the package's helper part.
		m.helpers.addType(sym, t)
		if _, ok := m.decls[sym]; !ok {
			m.decls[sym] = fmt.Sprintf("  llvm.mlir.global external constant %s() {addr_space = 0 : i32} : !llvm.ptr\n", mlir.Symbol(sym))
		}
		return sym
	}
	m.defined[sym] = true
	m.emitTypeDesc(sym, t)
	switch t.(type) {
	case *types.Pointer, *types.Slice, *types.Array, *types.Chan, *types.Map, *types.Signature, *types.Struct:
		m.tlinks = append(m.tlinks, sym)
	}
	return sym
}

func (m *moduleGen) emitTypeDesc(sym string, t types.Type) {
	sizes := m.p.opts.Sizes
	size := sizes.Sizeof(t)
	align := sizes.Alignof(t)
	ptrdata, bm := gcLayout(t, sizes)
	gcdata := cNull()
	if bm != nil {
		gsym := sym + ".gcdata"
		elems := make([]cv, len(bm))
		for i, x := range bm {
			elems[i] = cInt(int64(x), mlir.I8)
		}
		m.constGlobal(gsym, "linkonce_odr", true, cArray(mlir.I8, elems...))
		gcdata = cAddr(gsym)
	}
	var tflag int64
	switch types.Unalias(t).(type) {
	case *types.Named, *types.Basic:
		tflag |= tflagNamed
	}
	if types.Comparable(t) {
		tflag |= tflagComparable
		if isRegularMemory(t, sizes) {
			tflag |= tflagRegularMemory
		}
	}
	if isDirectIface(t) {
		tflag |= tflagDirectIface
	}
	uncommon := cNull()
	if u := m.uncommon(sym, t); u != "" {
		uncommon = cAddr(u)
	}
	str := m.p.runtimeTypeString(t)
	header := cAgg(tHeader,
		cI64(size), cI64(ptrdata), gcdata, m.cString(str), uncommon,
		cInt(kindOf(t), mlir.I8), cInt(align, mlir.I8), cInt(align, mlir.I8), cInt(tflag, mlir.I8), cInt(int64(int32(typeStringHash(str))), mlir.I32))

	var desc cv
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		desc = cStruct(header, cAddr(m.typeDescSym(u.Elem())))
	case *types.Slice:
		desc = cStruct(header, cAddr(m.typeDescSym(u.Elem())))
	case *types.Array:
		desc = cStruct(header, cAddr(m.typeDescSym(u.Elem())), cI64(u.Len()))
	case *types.Chan:
		dir := int64(3)
		switch u.Dir() {
		case types.RecvOnly:
			dir = 1
		case types.SendOnly:
			dir = 2
		}
		desc = cStruct(header, cAddr(m.typeDescSym(u.Elem())), cI64(dir))
	case *types.Map:
		desc = cStruct(header, cAddr(m.typeDescSym(u.Key())), cAddr(m.typeDescSym(u.Elem())))
	case *types.Signature:
		n := u.Params().Len() + u.Results().Len()
		params := cNull()
		if n > 0 {
			var es []cv
			for v := range u.Params().Variables() {
				es = append(es, cAddr(m.typeDescSym(v.Type())))
			}
			for v := range u.Results().Variables() {
				es = append(es, cAddr(m.typeDescSym(v.Type())))
			}
			psym := sym + ".params"
			m.constGlobal(psym, "linkonce_odr", true, cArray(mlir.Ptr, es...))
			params = cAddr(psym)
		}
		variadic := int64(0)
		if u.Variadic() {
			variadic = 1
		}
		call := cNull()
		if m.p.reflectCall {
			call = cAddr(m.callAdapter(u))
		}
		desc = cStruct(header, params, cInt(int64(u.Params().Len()), mlir.I16),
			cInt(int64(u.Results().Len()), mlir.I16), cInt(variadic, mlir.I8), call)
	case *types.Interface:
		ms := sortedIfaceMethods(u)
		methods := cNull()
		if len(ms) > 0 {
			var es []cv
			for _, fn := range ms {
				es = append(es, cStruct(m.cString(methodName(fn)), cAddr(m.typeDescSym(stripRecv(fn.Type().(*types.Signature))))))
			}
			msym := sym + ".imethods"
			m.constGlobal(msym, "linkonce_odr", true, cArray(mlir.Struct(tString, mlir.Ptr), es...))
			methods = cAddr(msym)
		}
		desc = cStruct(header, m.cString(pkgPathOf(t)), methods, cI64(int64(len(ms))))
	case *types.Struct:
		fields := cNull()
		if u.NumFields() > 0 {
			offs := sizes.Offsetsof(structFields(u))
			var es []cv
			for i := 0; i < u.NumFields(); i++ {
				fld := u.Field(i)
				name := fld.Name()
				emb := int64(0)
				if fld.Embedded() {
					emb = 1
				}
				es = append(es, cStruct(m.cString(name), m.cString(u.Tag(i)),
					cAddr(m.typeDescSym(fld.Type())), cI64(offs[i]<<1|emb)))
			}
			fsym := sym + ".fields"
			m.constGlobal(fsym, "linkonce_odr", true, cArray(mlir.Struct(tString, tString, mlir.Ptr, mlir.I64), es...))
			fields = cAddr(fsym)
		}
		desc = cStruct(header, m.cString(structPkgPath(u)), fields, cI64(int64(u.NumFields())))
	default:
		desc = header
	}
	linkage := "linkonce_odr"
	if m.pkg != nil && m.p.descOwner(t) == m.pkg {
		linkage = "weak_odr" // other modules refer to it
	}
	m.constGlobal(sym, linkage, true, desc)
}

// descOwner returns the package whose module defines the descriptor of t,
// or nil when every module that needs it has its own linkonce copy. A
// package level named type of a package in the program (and the pointer to
// it) belongs to its package, as in gc: modules would otherwise repeat the
// descriptors of every type they reach, with method tables, their wrappers
// and signatures. Release builds too: there each module copied each such
// descriptor 6.2 times on average (tuios), about 280 MB of the 836 MB of
// MLIR it emitted.
func (p *Program) descOwner(t types.Type) *ssa.Package {
	if pt, ok := t.(*types.Pointer); ok {
		t = types.Unalias(pt.Elem())
	}
	n, ok := t.(*types.Named)
	if !ok || n.TypeArgs().Len() > 0 || n.TypeParams().Len() > 0 {
		return nil
	}
	obj := n.Obj()
	if obj.Pkg() == nil || obj.Parent() != obj.Pkg().Scope() {
		return nil
	}
	return p.pkgOf[obj.Pkg()]
}

// emitOwnTypes defines the descriptors that belong to pkg's module.
func (m *moduleGen) emitOwnTypes(pkg *ssa.Package, names []string) {
	for _, n := range names {
		mt, ok := pkg.Members[n].(*ssa.Type)
		if !ok {
			continue
		}
		t := types.Unalias(mt.Type())
		if m.p.descOwner(t) != pkg {
			continue
		}
		m.typeDescSym(t)
		m.typeDescSym(types.NewPointer(t))
	}
}

func structFields(st *types.Struct) []*types.Var {
	vs := make([]*types.Var, st.NumFields())
	for i := range vs {
		vs[i] = st.Field(i)
	}
	return vs
}

func stripRecv(sig *types.Signature) *types.Signature {
	return types.NewSignatureType(nil, nil, nil, sig.Params(), sig.Results(), sig.Variadic())
}

// structPkgPath is the package path of a struct type descriptor, as gc
// writes it: the package of the first unexported field (all unexported
// field names of a struct come from one package), "" when every field is
// exported. It does not depend on a defined type's name: type T time.Time
// and time.Time share "time", so reflect finds their underlying types
// identical (ConvertibleTo, Convert).
func structPkgPath(u *types.Struct) string {
	for i := 0; i < u.NumFields(); i++ {
		if f := u.Field(i); !f.Exported() && f.Pkg() != nil {
			return rtPath(f.Pkg())
		}
	}
	return ""
}

// pkgPathOf returns the defining package path for named types, "" otherwise.
func pkgPathOf(t types.Type) string {
	if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil {
		return rtPath(n.Obj().Pkg())
	}
	return ""
}

// rtPath is the package path as gc shows it at run time (reflect,
// symbols, tracebacks): "main" for the main package (gc names it so
// whatever its import path), the import path otherwise, also for a
// package main that another package imports (a test build's package
// under test).
func rtPath(pkg *types.Package) string {
	if pkg.Name() == "main" {
		if _, ok := notMain.Load(pkg); !ok {
			return "main"
		}
	}
	return pkg.Path()
}

// notMain holds the packages named main that are not the program's main
// package (NewProgram): a test build's package under test.
var notMain sync.Map // *types.Package -> bool

// methodName is the runtime method name: bare when exported, else
// qualified with the package path.
func methodName(fn *types.Func) string {
	if fn.Exported() || fn.Pkg() == nil {
		return fn.Name()
	}
	return rtPath(fn.Pkg()) + "." + fn.Name()
}

// sortedIfaceMethods returns the methods of an interface in runtime order.
func sortedIfaceMethods(it *types.Interface) []*types.Func {
	ms := make([]*types.Func, it.NumMethods())
	for i := range ms {
		ms[i] = it.Method(i)
	}
	sort.Slice(ms, func(i, j int) bool { return methodName(ms[i]) < methodName(ms[j]) })
	return ms
}

// ifaceMethodIndex returns the itab slot of method fn in interface it.
func ifaceMethodIndex(it *types.Interface, fn *types.Func) int {
	name := methodName(fn)
	for i, m := range sortedIfaceMethods(it) {
		if methodName(m) == name {
			return i
		}
	}
	panic("method not in interface: " + name)
}

// uncommon emits the uncommontype of t if it needs one, returning its symbol.
func (m *moduleGen) uncommon(sym string, t types.Type) string {
	var named bool
	switch types.Unalias(t).(type) {
	case *types.Named, *types.Basic:
		named = true // defined and predeclared types carry ptrToThis
	}
	ms := m.p.methodSet(t)
	if !named && len(ms) == 0 {
		return ""
	}
	if _, ok := t.Underlying().(*types.Interface); ok {
		ms = nil
	}
	methods := cNull()
	tfns := cNull()
	mexprs := cNull()
	var xcount int64
	if len(ms) > 0 {
		var es, tfnEs, mexprEs []cv
		for _, sel := range ms {
			fn := sel.Obj().(*types.Func)
			if fn.Exported() {
				xcount++
			}
			ifn := cNull()
			tfn := cNull()
			if m.p.methodLive(fn, t) {
				if s := m.ifaceFunc(t, sel); s != "" {
					ifn = cAddr(s)
					// reflect makes method values of exported methods only
					// (reflect.Value.methodValue).
					if m.p.reflectCall && fn.Exported() {
						tfn = cAddr(m.methodValueWrapper(s, fn))
					}
				}
			}
			tfnEs = append(tfnEs, tfn)
			if m.p.reflectCall || m.p.keepExported {
				// reflect.Type.Method reads the entries of exported methods only.
				if fn.Exported() {
					mexprEs = append(mexprEs, m.methodExprEntry(t, sel))
				} else {
					mexprEs = append(mexprEs, cStruct(cNull(), cNull()))
				}
			}
			es = append(es, cStruct(m.cString(methodName(fn)),
				cAddr(m.typeDescSym(stripRecv(fn.Type().(*types.Signature)))), ifn))
		}
		msym := sym + ".methods"
		m.constGlobal(msym, "linkonce_odr", true, cArray(mlir.Struct(tString, mlir.Ptr, mlir.Ptr), es...))
		methods = cAddr(msym)
		if m.p.reflectCall {
			tsym := sym + ".tfns"
			m.constGlobal(tsym, "linkonce_odr", true, cArray(mlir.Ptr, tfnEs...))
			tfns = cAddr(tsym)
		}
		if m.p.reflectCall || m.p.keepExported {
			esym := sym + ".mexprs"
			m.constGlobal(esym, "linkonce_odr", true, cArray(mlir.Struct(mlir.Ptr, mlir.Ptr), mexprEs...))
			mexprs = cAddr(esym)
		}
	}
	// ptrToThis: *T for a defined non-pointer type T, and (as gc) for any
	// type with methods, so reflect.PointerTo(T) keeps the promoted methods
	// (struct{ Marshaler } in encoding/json).
	ptrToThis := cNull()
	if named || len(ms) > 0 {
		if _, isPtr := t.Underlying().(*types.Pointer); !isPtr {
			ptrToThis = cAddr(m.typeDescSym(types.NewPointer(t)))
		}
	}
	usym := sym + ".uncommon"
	m.constGlobal(usym, "linkonce_odr", true, cStruct(m.cString(pkgPathOf(t)), methods,
		cInt(int64(len(ms)), mlir.I32), cInt(xcount, mlir.I32), ptrToThis, tfns, mexprs))
	return usym
}

// methodSet returns the method selections of t in runtime order.
func (p *Program) methodSet(t types.Type) []*types.Selection {
	mset := p.prog.MethodSets.MethodSet(t)
	var out []*types.Selection
	for method := range mset.Methods() {
		if isGenericMethod(method) {
			continue // not part of the runtime method set
		}
		out = append(out, method)
	}
	sort.Slice(out, func(i, j int) bool {
		return methodName(out[i].Obj().(*types.Func)) < methodName(out[j].Obj().(*types.Func))
	})
	return out
}

// ifaceFunc returns the symbol of the itab entry for method sel of t: a
// function taking the interface data word as its first parameter.
func (m *moduleGen) ifaceFunc(t types.Type, sel *types.Selection) string {
	fn := m.p.prog.MethodValue(sel)
	if fn == nil {
		return ""
	}
	if m.tm.valType(t) == tP {
		return m.funcRef(fn)
	}
	// The data word points at a boxed value (or, for direct single field
	// aggregates, is the value's only word): load it and call the method.
	target := m.funcRef(fn)
	wsym := target + "$ifn"
	if m.defined[wsym] {
		return wsym
	}
	m.defined[wsym] = true
	params, ret := m.signature(fn)
	var b strings.Builder
	fmt.Fprintf(&b, "  llvm.func linkonce_odr %s(%%a0: %s", mlir.Symbol(wsym), tP)
	for i := 1; i < len(params); i++ {
		fmt.Fprintf(&b, ", %%a%d: %s", i, params[i])
	}
	b.WriteString(")")
	if ret != "" {
		b.WriteString(" -> " + ret)
	}
	wrapRecover := callsRecover(fn) && m.p.runtimeFunc("recoverWrapEnter") != nil
	if wrapRecover {
		// Recover in the method must see this wrapper as transparent.
		b.WriteString(" attributes {no_unwind, no_inline, passthrough = [[\"disable-tail-calls\", \"true\"], [\"frame-pointer\", \"all\"], \"nooutline\"]} {\n")
		enter := m.funcRef(m.p.runtimeFunc("recoverWrapEnter"))
		if m.p.opts.GOARCH == "wasm" { // no frame chain: see frameAddr
			fmt.Fprintf(&b, "    %%wfpi = llvm.mlir.constant(0 : i64) : i64\n")
		} else {
			fmt.Fprintf(&b, "    %%wz = llvm.mlir.constant(0 : i32) : i32\n")
			fmt.Fprintf(&b, "    %%wfp = llvm.call_intrinsic \"llvm.frameaddress.p0\"(%%wz) : (i32) -> !llvm.ptr\n")
			fmt.Fprintf(&b, "    %%wfpi = llvm.ptrtoint %%wfp : !llvm.ptr to i64\n")
		}
		fmt.Fprintf(&b, "    %%wold = llvm.call %s(%%wfpi) : (i64) -> i64\n", mlir.Symbol(enter))
	} else {
		b.WriteString(" attributes {no_unwind, passthrough = [[\"frame-pointer\", \"non-leaf\"]]} {\n")
	}
	if g := m.p.wasmDeferCalleeVar(); g != nil && callsRecover(fn) {
		// wasm recover token: invoked by a deferred call (the token names
		// this wrapper), it passes the token on to the method.
		fmt.Fprintf(&b, "    %%tokg = llvm.mlir.addressof %s : !llvm.ptr\n", mlir.Symbol(m.globalRef(g)))
		fmt.Fprintf(&b, "    %%tok = llvm.load %%tokg {alignment = 8 : i64} : !llvm.ptr -> i64\n")
		fmt.Fprintf(&b, "    %%tself = llvm.mlir.addressof %s : !llvm.ptr\n    %%tselfi = llvm.ptrtoint %%tself : !llvm.ptr to i64\n", mlir.Symbol(wsym))
		fmt.Fprintf(&b, "    %%ttgt = llvm.mlir.addressof %s : !llvm.ptr\n    %%ttgti = llvm.ptrtoint %%ttgt : !llvm.ptr to i64\n", mlir.Symbol(target))
		fmt.Fprintf(&b, "    %%tclaim = llvm.icmp \"eq\" %%tok, %%tselfi : i64\n    %%tnew = llvm.select %%tclaim, %%ttgti, %%tok : i1, i64\n")
		fmt.Fprintf(&b, "    llvm.store %%tnew, %%tokg {alignment = 8 : i64} : i64, !llvm.ptr\n")
	}
	recvT := params[0]
	src, srcT := "%a0", tP
	if isDirectIface(t) {
		fmt.Fprintf(&b, "    %%one = llvm.mlir.constant(1 : i64) : i64\n")
		fmt.Fprintf(&b, "    %%slot = llvm.alloca %%one x !llvm.ptr : (i64) -> !llvm.ptr\n")
		fmt.Fprintf(&b, "    llvm.store %%a0, %%slot : %s, !llvm.ptr\n", tP)
		src, srcT = "%slot", mlir.Ptr
	}
	if m.tm.isBig(t) || m.byRef(t) {
		// Big receivers, and receivers passed by reference (floatref.go),
		// are passed by pointer to the immutable boxed copy.
		fmt.Fprintf(&b, "    %%recv = llvm.bitcast %s : %s to %s\n", src, srcT, srcT)
	} else if isBool(t) {
		fmt.Fprintf(&b, "    %%r8 = llvm.load %s : %s -> i8\n    %%recv = llvm.trunc %%r8 : i8 to i1\n", src, srcT)
	} else {
		fmt.Fprintf(&b, "    %%recv = llvm.load %s : %s -> %s\n", src, srcT, recvT)
	}
	args := []string{"%recv"}
	for i := 1; i < len(params); i++ {
		args = append(args, fmt.Sprintf("%%a%d", i))
	}
	sig := fmt.Sprintf("(%s) -> %s", strings.Join(params, ", "), retOrVoid(ret))
	exit := ""
	if wrapRecover {
		exit = fmt.Sprintf("    llvm.call %s(%%wold) : (i64) -> ()\n", mlir.Symbol(m.funcRef(m.p.runtimeFunc("recoverWrapExit"))))
	}
	if ret == "" {
		fmt.Fprintf(&b, "    llvm.call %s(%s) : %s\n%s    llvm.return\n  }\n", mlir.Symbol(target), strings.Join(args, ", "), sig, exit)
	} else {
		fmt.Fprintf(&b, "    %%r = llvm.call %s(%s) : %s\n%s    llvm.return %%r : %s\n  }\n", mlir.Symbol(target), strings.Join(args, ", "), sig, exit, ret)
	}
	m.defs.WriteString(b.String())
	return wsym
}

// itabSym makes the itab for concrete type t and interface type it.
func (m *moduleGen) itabSym(t, iface types.Type) string {
	sym := "itab:" + m.p.canonical(t) + "," + m.p.canonical(iface)
	if m.defined[sym] {
		return sym
	}
	m.defined[sym] = true
	it := iface.Underlying().(*types.Interface)
	ms := sortedIfaceMethods(it)
	funs := make([]cv, len(ms))
	mset := m.p.prog.MethodSets.MethodSet(t)
	for i, im := range ms {
		sel := mset.Lookup(im.Pkg(), im.Name())
		if sel == nil {
			panic(fmt.Sprintf("itab: %v does not implement %v (missing %s)", t, iface, im.Name()))
		}
		if m.p.methodLive(im, nil) {
			funs[i] = cAddr(m.ifaceFunc(t, sel))
		} else {
			funs[i] = cNull() // never called through an interface
		}
	}
	m.constGlobal(sym, "linkonce_odr", true, cStruct(
		cAddr(m.typeDescSym(iface)), cAddr(m.typeDescSym(t)), cInt(0, mlir.I32), cInt(0, mlir.I32),
		cArray(mlir.Ptr, funs...)))
	return sym
}

func kindOf(t types.Type) int64 {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch u.Kind() {
		case types.Bool:
			return kindBool
		case types.Int:
			return kindInt
		case types.Int8:
			return kindInt8
		case types.Int16:
			return kindInt16
		case types.Int32:
			return kindInt32
		case types.Int64:
			return kindInt64
		case types.Uint:
			return kindUint
		case types.Uint8:
			return kindUint8
		case types.Uint16:
			return kindUint16
		case types.Uint32:
			return kindUint32
		case types.Uint64:
			return kindUint64
		case types.Uintptr:
			return kindUintptr
		case types.Float32:
			return kindFloat32
		case types.Float64:
			return kindFloat64
		case types.Complex64:
			return kindComplex64
		case types.Complex128:
			return kindComplex128
		case types.String:
			return kindString
		case types.UnsafePointer:
			return kindUnsafePointer
		}
	case *types.Array:
		return kindArray
	case *types.Chan:
		return kindChan
	case *types.Signature:
		return kindFunc
	case *types.Interface:
		return kindInterface
	case *types.Map:
		return kindMap
	case *types.Pointer:
		return kindPointer
	case *types.Slice:
		return kindSlice
	case *types.Struct:
		return kindStruct
	}
	panic(fmt.Sprintf("kindOf %v", t))
}

// gcLayout returns t's ptrdata (the bytes up to the end of its last
// pointer word, 0 without pointers) and its gcdata bitmap: one bit per
// pointer-sized word, covering all of t (rt_alloc precise mode); nil
// without pointers or when the bitmap would pass maxBitmapWords.
func gcLayout(t types.Type, sizes types.Sizes) (ptrdata int64, bm []byte) {
	words := ptrWords(t, sizes)
	if len(words) == 0 {
		return 0, nil
	}
	ps := ptrSize(sizes)
	last := words[len(words)-1]
	// ptrWords stops listing in very large arrays; the end of the last
	// pointer word comes from the layout instead.
	ptrdata = ptrEnd(t, sizes)
	nwords := max(sizes.Sizeof(t)/ps, last+1)
	if nwords > maxBitmapWords {
		return ptrdata, nil
	}
	bm = make([]byte, (nwords+7)/8)
	for _, w := range words {
		bm[w/8] |= 1 << (w % 8)
	}
	return ptrdata, bm
}

// ptrEnd is the number of leading bytes of t that can hold pointers: the
// end of its last pointer word (0 without pointers), from the layout, so
// it is exact for arrays too large to list word by word.
func ptrEnd(t types.Type, sizes types.Sizes) int64 {
	ps := ptrSize(sizes)
	switch u := t.Underlying().(type) {
	case *types.Basic:
		if u.Kind() == types.String || u.Kind() == types.UnsafePointer {
			return ps
		}
	case *types.Pointer, *types.Map, *types.Chan, *types.Signature, *types.Slice:
		return ps
	case *types.Interface:
		return 2 * ps
	case *types.Array:
		if u.Len() == 0 {
			return 0
		}
		if e := ptrEnd(u.Elem(), sizes); e > 0 {
			return (u.Len()-1)*sizes.Sizeof(u.Elem()) + e
		}
	case *types.Struct:
		offs := sizes.Offsetsof(structFields(u))
		var end int64
		for i := 0; i < u.NumFields(); i++ {
			if e := ptrEnd(u.Field(i).Type(), sizes); e > 0 {
				end = max(end, offs[i]+e)
			}
		}
		return end
	}
	return 0
}

// ptrSize is the size of a pointer: 8, or 4 on wasm (wasip1/wasm has
// 32-bit memory with 8-byte int and uintptr, internal/target).
func ptrSize(sizes types.Sizes) int64 { return sizes.Sizeof(types.Typ[types.UnsafePointer]) }

// ptrWords lists the pointer-sized words (ptrSize bytes) of t that hold
// pointers: the gcdata bitmap has one bit per word, as the runtime reads it
// (one bit per uintptr_t).
func ptrWords(t types.Type, sizes types.Sizes) []int64 {
	var out []int64
	ps := ptrSize(sizes)
	var walk func(t types.Type, off int64)
	walk = func(t types.Type, off int64) {
		switch u := t.Underlying().(type) {
		case *types.Basic:
			if u.Kind() == types.String || u.Kind() == types.UnsafePointer {
				out = append(out, off/ps)
			}
		case *types.Pointer, *types.Map, *types.Chan, *types.Signature, *types.Slice:
			out = append(out, off/ps)
		case *types.Interface:
			// The type or itab word and the data word.
			out = append(out, off/ps, off/ps+1)
		case *types.Array:
			es := sizes.Sizeof(u.Elem())
			if es == 0 || len(ptrWords(u.Elem(), sizes)) == 0 {
				return
			}
			for i := int64(0); i < u.Len(); i++ {
				walk(u.Elem(), off+i*es)
				if len(out) > maxBitmapWords*2 {
					return
				}
			}
		case *types.Struct:
			offs := sizes.Offsetsof(structFields(u))
			for i := 0; i < u.NumFields(); i++ {
				walk(u.Field(i).Type(), off+offs[i])
			}
		}
	}
	walk(t, 0)
	return out
}

// isRegularMemory: comparable with plain byte comparison (see type.go).
func isRegularMemory(t types.Type, sizes types.Sizes) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		i := u.Info()
		if i&(types.IsFloat|types.IsComplex|types.IsString) != 0 {
			return false
		}
		return true
	case *types.Pointer, *types.Chan:
		return true
	case *types.Array:
		return isRegularMemory(u.Elem(), sizes)
	case *types.Struct:
		offs := sizes.Offsetsof(structFields(u))
		var end int64
		for i := 0; i < u.NumFields(); i++ {
			ft := u.Field(i).Type()
			if u.Field(i).Name() == "_" || offs[i] != end || !isRegularMemory(ft, sizes) {
				return false // blank fields are not compared
			}
			end = offs[i] + sizes.Sizeof(ft)
		}
		return end == sizes.Sizeof(u)
	}
	return false
}

// runtimeTypeString formats t the way the gc runtime prints types.
func (p *Program) runtimeTypeString(t types.Type) string {
	var b strings.Builder
	p.writeRuntimeType(&b, t)
	return b.String()
}

// localTypeArgs returns, for a local type of a generic function in one
// instantiation, the type arguments gc prints after its name
// (main.result[int]): found by matching the type against the declared one.
func (p *Program) localTypeArgs(n *types.Named) []types.Type {
	obj := n.Obj()
	if obj.Pkg() == nil || obj.Parent() == obj.Pkg().Scope() || n.TypeArgs().Len() > 0 {
		return nil
	}
	info := p.infos[obj.Pkg()]
	if info == nil {
		return nil
	}
	var orig *types.Named
	for id, d := range info.Defs {
		if id.Pos() == obj.Pos() {
			if tn, ok := d.(*types.TypeName); ok {
				orig, _ = tn.Type().(*types.Named)
			}
			break
		}
	}
	if orig == nil || orig == n {
		return nil
	}
	bind := map[*types.TypeParam]types.Type{}
	unifyTypes(orig.Underlying(), n.Underlying(), bind, 0)
	if len(bind) == 0 {
		return nil
	}
	max := -1
	for tp := range bind {
		if tp.Index() > max {
			max = tp.Index()
		}
	}
	out := make([]types.Type, 0, max+1)
	for i := 0; i <= max; i++ {
		found := false
		for tp, t := range bind {
			if tp.Index() == i {
				out = append(out, t)
				found = true
			}
		}
		if !found {
			return nil
		}
	}
	return out
}

// unifyTypes binds the type parameters of a (the generic form) to the
// corresponding parts of b.
func unifyTypes(a, b types.Type, bind map[*types.TypeParam]types.Type, depth int) {
	if depth > 20 {
		return
	}
	if tp, ok := a.(*types.TypeParam); ok {
		bind[tp] = b
		return
	}
	switch x := a.(type) {
	case *types.Pointer:
		if y, ok := b.(*types.Pointer); ok {
			unifyTypes(x.Elem(), y.Elem(), bind, depth+1)
		}
	case *types.Slice:
		if y, ok := b.(*types.Slice); ok {
			unifyTypes(x.Elem(), y.Elem(), bind, depth+1)
		}
	case *types.Array:
		if y, ok := b.(*types.Array); ok {
			unifyTypes(x.Elem(), y.Elem(), bind, depth+1)
		}
	case *types.Map:
		if y, ok := b.(*types.Map); ok {
			unifyTypes(x.Key(), y.Key(), bind, depth+1)
			unifyTypes(x.Elem(), y.Elem(), bind, depth+1)
		}
	case *types.Chan:
		if y, ok := b.(*types.Chan); ok {
			unifyTypes(x.Elem(), y.Elem(), bind, depth+1)
		}
	case *types.Struct:
		if y, ok := b.(*types.Struct); ok && x.NumFields() == y.NumFields() {
			for i := 0; i < x.NumFields(); i++ {
				unifyTypes(x.Field(i).Type(), y.Field(i).Type(), bind, depth+1)
			}
		}
	case *types.Signature:
		if y, ok := b.(*types.Signature); ok && x.Params().Len() == y.Params().Len() && x.Results().Len() == y.Results().Len() {
			for i := 0; i < x.Params().Len(); i++ {
				unifyTypes(x.Params().At(i).Type(), y.Params().At(i).Type(), bind, depth+1)
			}
			for i := 0; i < x.Results().Len(); i++ {
				unifyTypes(x.Results().At(i).Type(), y.Results().At(i).Type(), bind, depth+1)
			}
		}
	case *types.Named:
		if y, ok := b.(*types.Named); ok && x.TypeArgs().Len() == y.TypeArgs().Len() {
			for i := 0; i < x.TypeArgs().Len(); i++ {
				unifyTypes(x.TypeArgs().At(i), y.TypeArgs().At(i), bind, depth+1)
			}
		}
	}
}

func (p *Program) writeRuntimeType(b *strings.Builder, t types.Type) {
	switch u := types.Unalias(t).(type) {
	case *types.Basic:
		if u.Kind() == types.UnsafePointer {
			b.WriteString("unsafe.Pointer")
		} else {
			b.WriteString(types.Typ[u.Kind()].Name()) // byte -> uint8, rune -> int32
		}
	case *types.Named:
		if u.Obj().Pkg() != nil {
			b.WriteString(u.Obj().Pkg().Name())
			b.WriteByte('.')
		}
		b.WriteString(u.Obj().Name())
		if la := p.localTypeArgs(u); len(la) > 0 {
			b.WriteByte('[')
			for i, a := range la {
				if i > 0 {
					b.WriteByte(',')
				}
				p.writeRuntimeType(b, a)
			}
			b.WriteByte(']')
		}
		if ta := u.TypeArgs(); ta != nil && ta.Len() > 0 {
			b.WriteByte('[')
			for i := 0; i < ta.Len(); i++ {
				if i > 0 {
					b.WriteByte(',')
				}
				p.writeRuntimeType(b, ta.At(i))
			}
			b.WriteByte(']')
		}
	case *types.Pointer:
		b.WriteByte('*')
		p.writeRuntimeType(b, u.Elem())
	case *types.Slice:
		b.WriteString("[]")
		p.writeRuntimeType(b, u.Elem())
	case *types.Array:
		fmt.Fprintf(b, "[%d]", u.Len())
		p.writeRuntimeType(b, u.Elem())
	case *types.Map:
		b.WriteString("map[")
		p.writeRuntimeType(b, u.Key())
		b.WriteByte(']')
		p.writeRuntimeType(b, u.Elem())
	case *types.Chan:
		switch u.Dir() {
		case types.SendRecv:
			b.WriteString("chan ")
			if c, ok := u.Elem().(*types.Chan); ok && c.Dir() == types.RecvOnly {
				b.WriteString("(")
				p.writeRuntimeType(b, u.Elem())
				b.WriteString(")")
				return
			}
		case types.SendOnly:
			b.WriteString("chan<- ")
		case types.RecvOnly:
			b.WriteString("<-chan ")
		}
		p.writeRuntimeType(b, u.Elem())
	case *types.Signature:
		b.WriteString("func")
		p.writeSig(b, u)
	case *types.Interface:
		if u.NumMethods() == 0 && u.NumEmbeddeds() == 0 {
			b.WriteString("interface {}")
			return
		}
		b.WriteString("interface {")
		for i, m := range sortedIfaceMethods(u) {
			if i > 0 {
				b.WriteByte(';')
			}
			b.WriteByte(' ')
			if !m.Exported() && m.Pkg() != nil {
				b.WriteString(m.Pkg().Name() + ".")
			}
			b.WriteString(m.Name())
			p.writeSig(b, m.Type().(*types.Signature))
		}
		b.WriteString(" }")
	case *types.Struct:
		if u.NumFields() == 0 {
			b.WriteString("struct {}")
			return
		}
		b.WriteString("struct {")
		for i := 0; i < u.NumFields(); i++ {
			if i > 0 {
				b.WriteByte(';')
			}
			b.WriteByte(' ')
			f := u.Field(i)
			if !f.Embedded() {
				b.WriteString(f.Name())
				b.WriteByte(' ')
			}
			p.writeRuntimeType(b, f.Type())
			if tag := u.Tag(i); tag != "" {
				fmt.Fprintf(b, " %q", tag)
			}
		}
		b.WriteString(" }")
	case *types.TypeParam:
		b.WriteString(u.Obj().Name())
	default:
		b.WriteString(t.String())
	}
}

func (p *Program) writeSig(b *strings.Builder, s *types.Signature) {
	b.WriteByte('(')
	for i := 0; i < s.Params().Len(); i++ {
		if i > 0 {
			b.WriteString(", ")
		}
		pt := s.Params().At(i).Type()
		if s.Variadic() && i == s.Params().Len()-1 {
			b.WriteString("...")
			pt = pt.(*types.Slice).Elem()
		}
		p.writeRuntimeType(b, pt)
	}
	b.WriteByte(')')
	switch s.Results().Len() {
	case 0:
	case 1:
		b.WriteByte(' ')
		p.writeRuntimeType(b, s.Results().At(0).Type())
	default:
		b.WriteString(" (")
		for i := 0; i < s.Results().Len(); i++ {
			if i > 0 {
				b.WriteString(", ")
			}
			p.writeRuntimeType(b, s.Results().At(i).Type())
		}
		b.WriteByte(')')
	}
}

var (
	_ = token.NoPos
	_ ssa.Value
)

// isGenericMethod reports whether a method has its own type parameters.
// Such methods cannot satisfy interfaces and have no runtime entry.
func isGenericMethod(sel *types.Selection) bool {
	return sel.Obj().(*types.Func).Signature().TypeParams().Len() > 0
}

// methodExprEntry returns {mtyp, fn} for reflect's Method(i).Func: mtyp is
// the descriptor of func(T, params...) results, fn a static func value of
// the method expression T.M (receiver as the first ordinary parameter).
// Both are nil when the method's code is pruned.
func (m *moduleGen) methodExprEntry(t types.Type, sel *types.Selection) cv {
	fn := sel.Obj().(*types.Func)
	if !m.p.methodLive(fn, t) {
		return cStruct(cNull(), cNull())
	}
	sig := fn.Type().(*types.Signature)
	vars := []*types.Var{types.NewParam(token.NoPos, nil, "recv", t)}
	for v := range sig.Params().Variables() {
		vars = append(vars, v)
	}
	esig := types.NewSignatureType(nil, nil, nil, types.NewTuple(vars...), sig.Results(), sig.Variadic())
	code := m.p.prog.MethodValue(sel)
	if code == nil {
		return cStruct(cNull(), cNull())
	}
	return cStruct(cAddr(m.typeDescSym(esig)), cAddr(m.funcValueSym(code)))
}
