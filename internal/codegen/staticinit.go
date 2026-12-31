package codegen

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"sort"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
	"golang.org/x/tools/go/ssa"
)

// Static initialization of package variables, like gc's staticinit: stores
// of constant data into package globals during the package init function
// become global initializers, and composite literal backing stores
// allocated there become private globals. This keeps init functions (and
// MLIR text) small for table-heavy packages.
//
// Only the straight-line part of the init body that runs exactly once is
// considered. A global (or literal object) is static only if every store
// into it in init is static and no location is stored twice.

type staticInit struct {
	m         *moduleGen
	skip      map[ssa.Instruction]bool
	cand      map[*ssa.Store]ssa.Value // candidate static stores and their roots
	order     map[ssa.Instruction]int  // position in the run-once blocks
	lastStore map[ssa.Value]int        // position of the last candidate store per object
	images    map[ssa.Value]*memImage  // *ssa.Global or heap *ssa.Alloc
	objSyms   map[*ssa.Alloc]string
	dynamic   map[ssa.Value]bool
	loads     []*ssa.UnOp // loads of local literal objects used as static values
	// runtime holds static heap literal objects whose slice is also used
	// by code that stays in init (a map literal's values): the allocation
	// becomes the address of the private global.
	runtime map[*ssa.Alloc]bool
	// loadOnly caches onlyLoaded; globalUses holds the package's uses of
	// its variables (staticglobal.go).
	loadOnly   map[*ssa.Global]bool
	globalUses map[*ssa.Global][]ssa.Instruction
	// analysis is set while analyzeStaticInit collects the stores of the
	// package init; candVal holds the static value of each candidate store.
	analysis bool
	candVal  map[*ssa.Store]cv
	// staticLoads are the loads of package variables read as static values
	// (staticglobal.go), for the checker (ssacheck.StaticLoads); noLoads
	// turns static loads off after the checker rejected one (fallback.go).
	staticLoads []*ssa.UnOp
	loadSeen    map[*ssa.UnOp]bool
	noLoads     bool
}

// memImage is the static content of a memory object of Go type t.
type memImage struct {
	t     types.Type
	leaf  *cv         // set for scalars that were stored
	elems []*memImage // structs and arrays (lazily created)
}

func (s *staticInit) image(t types.Type) *memImage { return &memImage{t: t} }

// at returns the sub image for a field or element index.
func (img *memImage) at(i int) *memImage {
	switch u := img.t.Underlying().(type) {
	case *types.Struct:
		if img.elems == nil {
			img.elems = make([]*memImage, u.NumFields())
		}
		if img.elems[i] == nil {
			img.elems[i] = &memImage{t: u.Field(i).Type()}
		}
		return img.elems[i]
	case *types.Array:
		if img.elems == nil {
			img.elems = make([]*memImage, u.Len())
		}
		if img.elems[i] == nil {
			img.elems[i] = &memImage{t: u.Elem()}
		}
		return img.elems[i]
	}
	return nil
}

// value renders the image as a constant of the memory type.
func (s *staticInit) value(img *memImage) cv {
	mt := s.m.tm.memType(img.t)
	if img.leaf != nil {
		if img.leaf.kind == cvImage {
			return s.value(img.leaf.img)
		}
		return *img.leaf
	}
	if img.elems == nil {
		return cZero(mt)
	}
	es := make([]cv, 0, len(img.elems)+1)
	switch u := img.t.Underlying().(type) {
	case *types.Struct:
		for i, e := range img.elems {
			if e == nil {
				es = append(es, cZero(s.m.tm.memType(u.Field(i).Type())))
			} else {
				es = append(es, s.value(e))
			}
		}
		// Explicit tail padding field, if the struct type has one.
		if n := s.m.tm.structFieldCount(u); n > len(es) {
			es = append(es, cZero(s.m.tm.structPadType(u)))
		}
	case *types.Array:
		for _, e := range img.elems {
			if e == nil {
				es = append(es, cZero(s.m.tm.memType(u.Elem())))
			} else {
				es = append(es, s.value(e))
			}
		}
	}
	return cAgg(mt, es...)
}

// runOnceBlocks returns the init body blocks that run exactly once, in
// order: the guard's "not yet initialized" successor and its chain of
// single-predecessor successors.
func runOnceBlocks(fn *ssa.Function) []*ssa.BasicBlock {
	if len(fn.Blocks) == 0 {
		return nil
	}
	b0 := fn.Blocks[0]
	iff, ok := b0.Instrs[len(b0.Instrs)-1].(*ssa.If)
	if !ok || len(b0.Succs) != 2 {
		return nil
	}
	_ = iff
	var out []*ssa.BasicBlock
	b := b0.Succs[1] // guard false: run the body
	for b != nil && len(b.Preds) == 1 {
		out = append(out, b)
		if len(b.Succs) != 1 {
			break
		}
		b = b.Succs[0]
	}
	return out
}

// analyzeStaticInit finds the static stores of the package init function.
func (m *moduleGen) analyzeStaticInit(pkg *ssa.Package) *staticInit {
	s := &staticInit{
		m:       m,
		skip:    map[ssa.Instruction]bool{},
		images:  map[ssa.Value]*memImage{},
		objSyms: map[*ssa.Alloc]string{},
		dynamic: map[ssa.Value]bool{},
		cand:    map[*ssa.Store]ssa.Value{},
		runtime: map[*ssa.Alloc]bool{},
		candVal: map[*ssa.Store]cv{},
	}
	init := pkg.Func("init")
	if init == nil {
		return s
	}
	s.noLoads = m.safe[m.p.symbol(init)]&famStaticLoad != 0
	blocks := runOnceBlocks(init)
	once := map[*ssa.BasicBlock]bool{}
	ninstrs, nstores := 0, 0
	for _, b := range blocks {
		once[b] = true
		ninstrs += len(b.Instrs)
		for _, instr := range b.Instrs {
			if _, ok := instr.(*ssa.Store); ok {
				nstores++
			}
		}
	}
	s.cand = make(map[*ssa.Store]ssa.Value, nstores)
	s.candVal = make(map[*ssa.Store]cv, nstores)
	// Candidate literal objects: heap allocations in the run-once blocks.
	order := make(map[ssa.Instruction]int, ninstrs)
	for _, b := range blocks {
		for _, instr := range b.Instrs {
			order[instr] = len(order)
			// Snapshot builds keep every literal object on the heap: a private
			// global the init writes into would be outside the snapshot.
			if a, ok := instr.(*ssa.Alloc); ok && !m.p.opts.InitSnapshot {
				s.images[a] = s.image(a.Type().(*types.Pointer).Elem())
			}
		}
	}
	s.order = order
	// Every store in init: static if in a run-once block with a static value.
	type store struct {
		st   *ssa.Store
		root ssa.Value
		path []int
		val  cv
	}
	stores := make([]store, 0, nstores)
	written := map[ssa.Value]map[string]bool{}
	s.analysis = true
	for _, b := range init.Blocks {
		for _, instr := range b.Instrs {
			st, ok := instr.(*ssa.Store)
			if !ok {
				continue
			}
			root, path, ok := addrPath(st.Addr)
			if !ok {
				if root != nil {
					s.dynamic[root] = true
				}
				continue
			}
			if g, ok := root.(*ssa.Global); ok && (g.Pkg != pkg || strings.Contains(g.Name(), "$")) {
				continue // other packages' globals, init$guard
			}
			if _, ok := root.(*ssa.Alloc); ok && s.images[root] == nil {
				continue
			}
			if !once[b] {
				s.dynamic[root] = true
				continue
			}
			key := fmt.Sprint(path)
			if written[root] == nil {
				written[root] = map[string]bool{}
			}
			if written[root][key] {
				s.dynamic[root] = true
				continue
			}
			written[root][key] = true
			v, ok := s.staticValue(st.Val)
			if !ok {
				s.dynamic[root] = true
				continue
			}
			stores = append(stores, store{st, root, path, v})
			s.cand[st] = root
			s.candVal[st] = v
		}
	}
	s.analysis = false
	// A literal object stays static only if all its uses are static stores
	// into it, address computations, and the value it is stored or sliced as.
	changed := true
	for changed {
		changed = false
		for v := range s.images {
			a, ok := v.(*ssa.Alloc)
			if !ok || s.dynamic[a] {
				continue
			}
			if !s.allocUsesStatic(a) {
				s.dynamic[a] = true
				changed = true
			}
		}
		// A store whose value refers to a dynamic object is dynamic.
		for _, st := range stores {
			if !s.dynamic[st.root] && s.refersDynamic(st.st.Val) {
				s.dynamic[st.root] = true
				changed = true
			}
		}
	}
	for _, st := range stores {
		if s.dynamic[st.root] {
			continue
		}
		img := s.images[st.root]
		if img == nil {
			img = s.image(st.root.Type().(*types.Pointer).Elem())
			s.images[st.root] = img
		}
		for _, i := range st.path {
			img = img.at(i)
		}
		v := st.val
		img.leaf = &v
		s.skip[st.st] = true
	}
	if optDeadInit {
		s.removeDeadInit(pkg, blocks)
	}
	// Address computations used only by skipped stores are skipped too.
	for _, b := range blocks {
		for _, instr := range slices.Backward(b.Instrs) {

			switch x := instr.(type) {
			case *ssa.IndexAddr, *ssa.FieldAddr:
				// Never one that can panic (index out of range, nil base):
				// skipping it would drop the panic (tests/run/audit/deadinit_*).
				if allSkipped(s.skip, *x.(ssa.Value).Referrers()) && !s.m.p.instrMayPanic(instr, map[ssa.Value]bool{}) {
					s.skip[instr] = true
				}
			case *ssa.Alloc:
				if !s.dynamic[x] && s.images[x] != nil && allSkipped(s.skip, *x.Referrers()) {
					s.skip[instr] = true
				}
			case *ssa.UnOp:
				if a, ok := x.X.(*ssa.Alloc); ok && x.Op == token.MUL && s.isStaticObj(a) && allSkipped(s.skip, *x.Referrers()) {
					s.skip[instr] = true
				}
			case *ssa.Slice:
				if a, ok := x.X.(*ssa.Alloc); ok && s.isStaticObj(a) && allSkipped(s.skip, *x.Referrers()) {
					s.skip[instr] = true
				}
			}
		}
	}
	return s
}

func allSkipped(skip map[ssa.Instruction]bool, refs []ssa.Instruction) bool {
	for _, r := range refs {
		if _, ok := r.(*ssa.DebugRef); ok {
			continue
		}
		if !skip[r] {
			return false
		}
	}
	return true
}

func (s *staticInit) isStaticObj(a *ssa.Alloc) bool {
	return s.images[a] != nil && !s.dynamic[a]
}

// storesBefore reports whether every store into a precedes instr.
func (s *staticInit) storesBefore(a *ssa.Alloc, instr ssa.Instruction) bool {
	pos, ok := s.order[instr]
	if !ok {
		return false
	}
	if s.lastStore == nil {
		s.lastStore = map[ssa.Value]int{}
		for st, root := range s.cand {
			p, ok := s.order[st]
			if !ok {
				p = 1 << 30
			}
			if p > s.lastStore[root] {
				s.lastStore[root] = p
			}
		}
	}
	return s.lastStore[a] <= pos
}

// allocUsesStatic checks the uses of a literal object.
func (s *staticInit) allocUsesStatic(a *ssa.Alloc) bool {
	var check func(v ssa.Value) bool
	check = func(v ssa.Value) bool {
		for _, r := range *v.Referrers() {
			switch x := r.(type) {
			case *ssa.DebugRef:
			case *ssa.IndexAddr:
				if _, ok := x.Index.(*ssa.Const); !ok || x.X != v || !check(x) {
					return false
				}
			case *ssa.FieldAddr:
				if x.X != v || !check(x) {
					return false
				}
			case *ssa.Store:
				if x.Addr != v {
					// The object's address is stored: only into a static location.
					root, ok := s.cand[x]
					if v != ssa.Value(a) || !ok || s.dynamic[root] {
						return false
					}
				}
			case *ssa.UnOp:
				if a.Heap || v != ssa.Value(a) || x.Op != token.MUL {
					return false
				}
				for _, rr := range *x.Referrers() {
					if _, ok := rr.(*ssa.DebugRef); ok {
						continue
					}
					st, ok := rr.(*ssa.Store)
					if !ok || st.Val != x {
						return false
					}
					root, ok := s.cand[st]
					if !ok || s.dynamic[root] {
						return false
					}
				}
				// Every store into a must come before the load.
				if !s.storesBefore(a, x) {
					return false
				}
			case *ssa.Slice:
				if v != ssa.Value(a) || x.Low != nil || x.High != nil || x.Max != nil {
					return false
				}
				used := false // by code that stays in init
				for _, rr := range *x.Referrers() {
					if _, ok := rr.(*ssa.DebugRef); ok {
						continue
					}
					st, ok := rr.(*ssa.Store)
					if !ok || st.Val != x {
						used = true
						continue
					}
					root, ok := s.cand[st]
					if !ok || s.dynamic[root] {
						return false
					}
				}
				if used {
					// The slice is built at run time from the static
					// object, so every store into it must come first.
					if !a.Heap || !s.storesBefore(a, x) {
						return false
					}
					s.runtime[a] = true
				}
			default:
				return false
			}
		}
		return true
	}
	return check(a)
}

// refersDynamic reports whether a static value refers to a literal object
// that turned out dynamic.
func (s *staticInit) refersDynamic(v ssa.Value) bool {
	switch x := v.(type) {
	case *ssa.Alloc:
		return s.dynamic[x] || s.images[x] == nil
	case *ssa.Slice:
		return s.refersDynamic(x.X)
	case *ssa.MakeInterface:
		return s.refersDynamic(x.X)
	case *ssa.UnOp:
		if a, ok := x.X.(*ssa.Alloc); ok {
			return s.dynamic[a] || s.images[a] == nil
		}
		if g, ok := x.X.(*ssa.Global); ok && optMapLitAll { // a static load (staticglobal.go; MARMOT_MAPLIT_ALL, on by default)
			return s.dynamic[g]
		}
	}
	return false
}

// addrPath decomposes an address into a root object and constant indices.
func addrPath(addr ssa.Value) (root ssa.Value, path []int, ok bool) {
	switch x := addr.(type) {
	case *ssa.Global:
		return x, nil, true
	case *ssa.Alloc:
		return x, nil, true
	case *ssa.FieldAddr:
		r, p, ok := addrPath(x.X)
		if !ok {
			return r, nil, false
		}
		return r, append(p, x.Field), true
	case *ssa.IndexAddr:
		r, p, ok := addrPath(x.X)
		if !ok {
			return r, nil, false
		}
		if _, isArr := x.X.Type().Underlying().(*types.Pointer); !isArr {
			return r, nil, false
		}
		c, isConst := x.Index.(*ssa.Const)
		if !isConst {
			return r, nil, false
		}
		return r, append(p, int(c.Int64())), true
	}
	return nil, nil, false
}

// staticValue returns the constant memory form of an SSA value, if it is
// known at compile time.
func (s *staticInit) staticValue(v ssa.Value) (cv, bool) {
	m := s.m
	t := v.Type()
	mt := m.tm.memType(t)
	switch x := v.(type) {
	case *ssa.Const:
		return m.constCV(x.Value, t)
	case *ssa.Function:
		if len(x.FreeVars) > 0 {
			return cv{}, false
		}
		return cAddr(m.funcValueSym(x)), true
	case *ssa.ChangeType:
		// A conversion between types with the same underlying type keeps the
		// bits: scan: scanCode in a literal is changetype scanFunc <- func(...)
		// (glint's langTable). Only of operands that name no literal object:
		// an object's uses (allocUsesStatic) do not follow a ChangeType.
		switch x.X.(type) {
		case *ssa.Function, *ssa.Global, *ssa.Const:
			v, ok := s.staticValue(x.X)
			if ok {
				v.typ = mt
			}
			return v, ok
		}
		return cv{}, false
	case *ssa.Global:
		if m.p.opts.Sizes.Sizeof(x.Type().(*types.Pointer).Elem()) == 0 {
			return cAddr(m.zeroBase()), true
		}
		return cAddr(m.globalRef(x)), true
	case *ssa.Alloc:
		if !x.Heap || s.images[x] == nil {
			return cv{}, false
		}
		if m.p.opts.Sizes.Sizeof(x.Type().(*types.Pointer).Elem()) == 0 {
			return cAddr(m.zeroBase()), true
		}
		return cAddr(s.objSym(x)), true
	case *ssa.UnOp:
		if g, ok := x.X.(*ssa.Global); ok && optMapLitAll {
			return s.staticGlobalLoad(g, x) // staticglobal.go; MARMOT_MAPLIT_ALL, on by default
		}
		// *t of a local composite literal: its image, once complete.
		a, ok := x.X.(*ssa.Alloc)
		if !ok || a.Heap || x.Op != token.MUL || s.images[a] == nil {
			return cv{}, false
		}
		s.loads = append(s.loads, x)
		return cv{kind: cvImage, img: s.images[a], typ: mt}, true
	case *ssa.Slice:
		a, ok := x.X.(*ssa.Alloc)
		if !ok || s.images[a] == nil || x.Low != nil || x.High != nil || x.Max != nil {
			return cv{}, false
		}
		at, ok := a.Type().(*types.Pointer).Elem().Underlying().(*types.Array)
		if !ok {
			return cv{}, false
		}
		return cAgg(mt, cAddr(s.objSym(a)), cI64(at.Len()), cI64(at.Len())), true
	case *ssa.MakeInterface:
		tw := ""
		if isEmptyInterface(t) {
			tw = m.typeDescSym(x.X.Type())
		} else {
			tw = m.itabSym(x.X.Type(), t)
		}
		var data cv
		if isDirectIface(x.X.Type()) {
			d, ok := s.staticValue(x.X)
			if !ok || d.typ != mlir.Ptr {
				return cv{}, false
			}
			data = d
		} else if m.p.opts.Sizes.Sizeof(x.X.Type()) == 0 {
			data = cAddr(m.zeroBase())
		} else if c, ok := x.X.(*ssa.Const); ok {
			data = cAddr(m.constBox(c))
		} else {
			return cv{}, false
		}
		return cAgg(tIface, cAddr(tw), data), true
	}
	return cv{}, false
}

// runtimeObj returns the private global standing for heap allocation a of
// the init function, if a is a static object used at run time.
func (s *staticInit) runtimeObj(a *ssa.Alloc) (string, bool) {
	if s == nil || !s.runtime[a] || !s.isStaticObj(a) {
		return "", false
	}
	return s.objSym(a), true
}

// objSym returns the private global holding a static literal object.
func (s *staticInit) objSym(a *ssa.Alloc) string {
	if sym, ok := s.objSyms[a]; ok {
		return sym
	}
	s.m.nstr++
	sym := fmt.Sprintf(".lit.%d", s.m.nstr)
	s.objSyms[a] = sym
	return sym
}

// emitObjects defines the static literal objects.
func (s *staticInit) emitObjects() {
	s.checkLoads()
	// Sorted by symbol so the module text is deterministic (object cache).
	allocs := make([]*ssa.Alloc, 0, len(s.objSyms))
	for a := range s.objSyms {
		allocs = append(allocs, a)
	}
	sort.Slice(allocs, func(i, j int) bool {
		return len(s.objSyms[allocs[i]]) < len(s.objSyms[allocs[j]]) ||
			len(s.objSyms[allocs[i]]) == len(s.objSyms[allocs[j]]) && s.objSyms[allocs[i]] < s.objSyms[allocs[j]]
	})
	for _, a := range allocs {
		sym := s.objSyms[a]
		if s.dynamic[a] {
			continue // referenced only by stores that stayed dynamic
		}
		t := a.Type().(*types.Pointer).Elem()
		s.m.constGlobalIn(sym, "private", false, s.value(s.images[a]), s.m.noptrSectionOf(t, sym, false))
		s.m.noteGCVarOf(t, sym)
	}
}

// constCV converts a Go constant to its memory form.
func (m *moduleGen) constCV(c constant.Value, t types.Type) (cv, bool) {
	mt := m.tm.memType(t)
	if c == nil {
		return cZero(mt), true
	}
	b, ok := t.Underlying().(*types.Basic)
	if !ok {
		return cv{}, false
	}
	switch {
	case b.Info()&types.IsBoolean != 0:
		if constant.BoolVal(c) {
			return cInt(1, mlir.I8), true
		}
		return cInt(0, mlir.I8), true
	case b.Info()&types.IsInteger != 0:
		if i, ok := constant.Int64Val(c); ok {
			return cInt(i, mt), true
		}
		u, _ := constant.Uint64Val(c)
		return cInt(int64(u), mt), true
	case b.Info()&types.IsFloat != 0:
		f, _ := constant.Float64Val(constant.ToFloat(c))
		return cFloat(f, mt), true
	case b.Info()&types.IsComplex != 0:
		et := complexElem(mt)
		re, _ := constant.Float64Val(constant.ToFloat(constant.Real(c)))
		im, _ := constant.Float64Val(constant.ToFloat(constant.Imag(c)))
		return cAgg(mt, cFloat(re, et), cFloat(im, et)), true
	case b.Info()&types.IsString != 0:
		return m.cString(constant.StringVal(c)), true
	}
	return cv{}, false
}

var _ = token.NoPos

// deadInitSafe reports whether instr cannot panic, so dropping it with an
// unused initializer cannot change behavior.
func deadInitSafe(p *Program, instr ssa.Instruction) bool {
	switch x := instr.(type) {
	case *ssa.MapUpdate:
		// The map is a candidate make (checked by the caller); only the key
		// can panic, by being an interface holding an uncomparable value.
		return !containsInterface(x.Key.Type(), 0)
	case *ssa.MakeSlice:
		// Constant sizes still panic when too large (make([]byte, 1<<62)
		// compiles); accept only sizes far below any allocation limit.
		lc, ok1 := x.Len.(*ssa.Const)
		cc, ok2 := x.Cap.(*ssa.Const)
		if !ok1 || !ok2 || lc.Value == nil || cc.Value == nil {
			return false
		}
		n, exact := constant.Int64Val(cc.Value)
		elem := x.Type().Underlying().(*types.Slice).Elem()
		size := p.sizes().Sizeof(elem)
		return exact && n >= 0 && n <= 1<<24 && size <= 1<<12
	case *ssa.Store:
		// Stores into the dead variable or a literal object (both non-nil
		// addresses); the address computation is judged on its own.
		return true
	}
	return !p.instrMayPanic(instr, map[ssa.Value]bool{})
}

// resultHasPointers reports whether a value of type t, a call's result tuple
// included, holds a word the collector scans: an Extract of one result of a
// call that stays holds a reference to it (var cwd, err = Getwd() in os on
// darwin).
func resultHasPointers(t types.Type) bool {
	if tu, ok := t.(*types.Tuple); ok {
		for v := range tu.Variables() {
			if hasPointers(v.Type()) {
				return true
			}
		}
		return false
	}
	return hasPointers(t)
}

// removeDeadInit drops the initialization of package variables that the
// program never reads (like the gc linker's dead map initializers), along
// with the side effect free computations that only feed them.
func (s *staticInit) removeDeadInit(pkg *ssa.Package, blocks []*ssa.BasicBlock) {
	p := s.m.p
	n := 0
	for _, b := range blocks {
		n += len(b.Instrs)
	}
	cand := make(map[ssa.Instruction]bool, n)
	list := make([]ssa.Instruction, 0, n)
	for _, b := range blocks {
		for _, instr := range b.Instrs {
			ok := false
			switch x := instr.(type) {
			case *ssa.Store:
				root, _, isPath := addrPath(x.Addr)
				if g, isG := root.(*ssa.Global); isPath && isG {
					ok = g.Pkg == pkg && p.globalDead(g)
				} else if _, isA := root.(*ssa.Alloc); isPath && isA {
					ok = true // only if the object itself goes (checked below)
				}
			case *ssa.MakeMap, *ssa.MapUpdate, *ssa.MakeSlice, *ssa.Alloc, *ssa.MakeInterface,
				*ssa.MakeClosure, *ssa.Slice, *ssa.IndexAddr, *ssa.FieldAddr, *ssa.Convert,
				*ssa.ChangeType, *ssa.ChangeInterface, *ssa.Field, *ssa.Index, *ssa.Extract,
				*ssa.DebugRef:
				ok = true
			case *ssa.UnOp:
				ok = x.Op != token.ARROW
			case *ssa.BinOp:
				ok = x.Op != token.QUO && x.Op != token.REM
			}
			// Dropping an initializer must not drop a panic
			// (tests/run/audit/deadinit_*): only computations the may-panic
			// rules clear go, plus map updates with keys that cannot be
			// uncomparable and slices made with constant sizes.
			if ok && !deadInitSafe(p, instr) {
				ok = false
			}
			if ok {
				cand[instr] = true
				list = append(list, instr)
			}
		}
	}
	gone := func(i ssa.Instruction) bool { return cand[i] || s.skip[i] }
	for changed := true; changed; {
		changed = false
		for _, instr := range list {
			if !cand[instr] {
				continue
			}
			keep := false
			if v, ok := instr.(ssa.Value); ok {
				if refs := v.Referrers(); refs != nil {
					for _, r := range *refs {
						if !gone(r) {
							keep = true
							break
						}
					}
				}
			}
			// A value that stays (a call result, say os.Stdout =
			// NewFile(...)) must not lose a reference that this instruction
			// makes: a store, a map update, an interface or a slice element
			// that goes would leave the object unreachable and let its
			// finalizer run (tests/run/audit/deadinit_finalizer).
			for _, o := range instr.Operands(nil) {
				if oi, ok := (*o).(ssa.Instruction); ok && !gone(oi) && resultHasPointers((*o).Type()) {
					keep = true
				}
			}
			switch x := instr.(type) {
			case *ssa.Store:
				root, _, _ := addrPath(x.Addr)
				if a, isA := root.(*ssa.Alloc); isA && !cand[a] {
					keep = true
				}
				if ai, ok := x.Addr.(ssa.Instruction); ok && !gone(ai) {
					keep = true
				}
			case *ssa.MapUpdate:
				if mi, ok := x.Map.(ssa.Instruction); !ok || !cand[mi] {
					keep = true
				}
			}
			if keep {
				delete(cand, instr)
				changed = true
			}
		}
	}
	for instr := range cand {
		if _, isDebug := instr.(*ssa.DebugRef); isDebug {
			continue
		}
		s.skip[instr] = true
	}
	if p.passcheck.On("escape") && len(cand) > 0 {
		// verify/ssacheck/deadinit.go decides each drop again on its own rules.
		init := pkg.Func("init")
		uses := p.deadInitUses.Get(func() []*ssa.Function { return p.liveFuncs })
		linked := func(g *ssa.Global) bool {
			return p.varLinkname[g.Pkg.Pkg.Path()+"."+g.Name()] || p.varLinkname[s.m.globalSym(g)]
		}
		n, bad := ssacheck.DeadInit(init, cand, gone, uses, linked)
		s.m.vc.DeadInit.Add(int64(n))
		if len(bad) > 0 {
			s.m.errorf(p.errorf(init.Pos(), "%s", ssacheck.Reject("escape", "a dropped initializer: "+strings.Join(bad, "; "))))
		}
	}
}
