package codegen

import (
	"fmt"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
)

// Loads of static package variables as static values (MARMOT_MAPLIT_ALL, on by default).
// unicode's Categories is map[string]*RangeTable{"C": C, "Cc": Cc, ...}:
// each value is a load of a package variable that static init already made
// a global initializer (C = _C), so the load is a constant, but the map
// literal saw a load and built every entry by code (27 KB of unicode.init
// on wasm). gc's staticinit reads such variables as their static value too
// (staticcopy).
//
// While analyzeStaticInit collects the stores of init (C = _C in unicode),
// a load of g reads the value of g's one store, when that store stores the
// whole of g, is a candidate before the load, and nothing else writes g. If
// g turns dynamic later, refersDynamic makes the loading store dynamic too.
//
// After the analysis, a load of g in the package init function reads g's
// static image when
// - every store into g is a static store of the init's run-once part,
//   folded into g's initializer, and the load comes after them;
// - no other instruction of the package uses g but loads: no other store,
//   no address of g or of a part of it taken, so nothing writes g before
//   the load (other packages write it only in their init functions, which
//   run after this one, and never by a linkname here: those are excluded).

// staticGlobalLoad returns the static value a load of g reads, if any.
func (s *staticInit) staticGlobalLoad(g *ssa.Global, load *ssa.UnOp) (cv, bool) {
	if !optMapLitAll || load.Op != token.MUL || s.m == nil {
		return cv{}, false
	}
	st := s.m.static
	if s.analysis {
		st = s
	}
	if st == nil || st.noLoads || st.dynamic[g] || (!s.analysis && st.images[g] == nil) {
		return cv{}, false
	}
	fn := load.Parent()
	if fn == nil || fn.Pkg != g.Pkg || fn != g.Pkg.Func("init") || strings.Contains(g.Name(), "$") {
		return cv{}, false
	}
	if s.m.p.linknamed(g) {
		return cv{}, false
	}
	pos, ok := st.order[load]
	if !ok {
		return cv{}, false // not in the run-once part
	}
	if s.analysis {
		v, ok := st.storedValue(g, pos)
		if ok {
			st.noteLoad(load)
		}
		return v, ok
	}
	for store, root := range st.cand {
		if root == ssa.Value(g) && st.order[store] > pos {
			return cv{}, false
		}
	}
	if !st.onlyLoaded(g) {
		return cv{}, false
	}
	st.noteLoad(load)
	return st.value(st.images[g]), true
}

// noteLoad records a load read as a static value, for the checker.
func (s *staticInit) noteLoad(load *ssa.UnOp) {
	if s.loadSeen == nil {
		s.loadSeen = map[*ssa.UnOp]bool{}
	}
	if !s.loadSeen[load] {
		s.loadSeen[load] = true
		s.staticLoads = append(s.staticLoads, load)
	}
}

// checkLoads runs the static load checker (ssacheck.StaticLoads, with the
// escape checkers) over the loads of this package's init read as static
// values. A reject turns static loads off for this init in the next pass
// (fallback.go), or fails the build when that cannot help.
func (s *staticInit) checkLoads() {
	p := s.m.p
	if len(s.staticLoads) == 0 || !p.passcheck.On("escape") {
		return
	}
	init := s.staticLoads[0].Parent()
	uses := p.allUses.Get(func() []*ssa.Function {
		fns := make([]*ssa.Function, 0, 1024)
		for fn := range ssautil.AllFunctions(p.prog) {
			fns = append(fns, fn)
		}
		return fns
	})
	linked := func(g *ssa.Global) bool {
		return p.varLinkname[g.Pkg.Pkg.Path()+"."+g.Name()] || p.varLinkname[s.m.globalSym(g)]
	}
	n, bad := ssacheck.StaticLoads(init, s.staticLoads, uses, linked)
	s.m.vc.StaticLoad.Add(int64(n))
	if len(bad) == 0 {
		return
	}
	if p.fb.strict || s.noLoads {
		s.m.errorf(p.errorf(init.Pos(), "%s", ssacheck.Reject("escape", strings.Join(bad, "; "))))
		return
	}
	// The warning names init itself (Fallback.Message): drop it from the reason.
	what := strings.TrimPrefix(bad[0], init.String()+": ")
	if len(bad) > 1 {
		what += fmt.Sprintf(" (and %d more)", len(bad)-1)
	}
	pos := ""
	if q := p.fset.Position(init.Pos()); q.IsValid() {
		pos = fmt.Sprintf("%s:%d", q.Filename, q.Line)
	}
	s.m.fb = append(s.m.fb, fallbackReq{sym: p.symbol(init), fam: famStaticLoad,
		fb: Fallback{Func: init.String(), Pos: pos, Checker: "escape", What: what}})
}

// storedValue returns the value of g's one store during the analysis: a
// candidate store of the whole of g before position pos, and only loads
// besides it.
func (s *staticInit) storedValue(g *ssa.Global, pos int) (cv, bool) {
	if !s.onlyLoaded(g) {
		return cv{}, false
	}
	var one *ssa.Store
	for _, use := range s.globalUses[g] {
		if st, ok := use.(*ssa.Store); ok {
			if one != nil || st.Addr != ssa.Value(g) {
				return cv{}, false
			}
			one = st
		}
	}
	if one == nil {
		return cv{}, false
	}
	at, ok := s.order[one]
	v, static := s.candVal[one]
	if !ok || !static || at > pos {
		return cv{}, false
	}
	return v, true
}

// onlyLoaded reports whether the package's code uses g only in loads and in
// its static init stores (cached per variable, after the analysis: during it
// the candidate stores are not all known yet).
func (s *staticInit) onlyLoaded(g *ssa.Global) bool {
	if v, ok := s.loadOnly[g]; ok {
		return v
	}
	if s.loadOnly == nil {
		s.loadOnly = map[*ssa.Global]bool{}
		s.globalUses = globalUses(g.Pkg)
	}
	if s.globalUses == nil { // a package with generics: not all bodies are members
		return false
	}
	ok := true
	for _, use := range s.globalUses[g] {
		switch x := use.(type) {
		case *ssa.UnOp:
			if x.Op == token.MUL && x.X == ssa.Value(g) {
				continue
			}
		case *ssa.Store:
			if _, static := s.cand[x]; static && !s.dynamic[g] {
				continue
			}
		case *ssa.DebugRef:
			continue
		}
		ok = false
		break
	}
	if !s.analysis {
		s.loadOnly[g] = ok
	}
	return ok
}

// globalUses lists, per package variable of pkg, the instructions of pkg's
// functions (closures and methods included) that name it as an operand.
// nil for a package that declares generic functions or types: the bodies of
// their instances are not members of the package.
func globalUses(pkg *ssa.Package) map[*ssa.Global][]ssa.Instruction {
	for _, mem := range pkg.Members {
		switch x := mem.(type) {
		case *ssa.Function:
			if x.TypeParams().Len() > 0 {
				return nil
			}
		case *ssa.Type:
			if n, ok := x.Type().(*types.Named); ok && n.TypeParams().Len() > 0 {
				return nil
			}
		}
	}
	uses := map[*ssa.Global][]ssa.Instruction{}
	seen := map[*ssa.Function]bool{}
	var visit func(fn *ssa.Function)
	visit = func(fn *ssa.Function) {
		if fn == nil || seen[fn] {
			return
		}
		seen[fn] = true
		var ops []*ssa.Value
		for _, b := range fn.Blocks {
			for _, instr := range b.Instrs {
				ops = instr.Operands(ops[:0])
				for _, op := range ops {
					if op == nil {
						continue
					}
					if g, ok := (*op).(*ssa.Global); ok && g.Pkg == pkg {
						uses[g] = append(uses[g], instr)
					}
				}
			}
		}
		for _, an := range fn.AnonFuncs {
			visit(an)
		}
	}
	for _, mem := range pkg.Members {
		switch x := mem.(type) {
		case *ssa.Function:
			visit(x)
		case *ssa.Type:
			for _, t := range []types.Type{x.Type(), types.NewPointer(x.Type())} {
				for sel := range pkg.Prog.MethodSets.MethodSet(t).Methods() {
					visit(pkg.Prog.MethodValue(sel))
				}
			}
		}
	}
	return uses
}
