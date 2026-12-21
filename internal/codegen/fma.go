package codegen

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// Fused multiply-add, matching gc exactly: on arm64 gc
// rewrites a+x*y, a-x*y, x*y-a and the negated forms into FMADD, FMSUB,
// FNMSUB, FNMADD (cmd/compile/internal/ssa/_gen/ARM64.rules), with no
// single-use condition. An explicit conversion to a float type rounds its
// value (gc inserts a rounding op), which blocks fusion: float64(x*y) + z,
// and also float64(p) + z and q := float64(p); q + z where p is a product.
// go/ssa drops a conversion to the same type, so the positions of
// FMABlocked cover the product directly under a conversion, and
// findRounded covers the others from the debug references of the function.
// On other targets nothing is fused and the contract flag is never set.
// Kernel funcs and package gpu never fuse (findUnfused, gpukernel.go).

// collectFMABlocks sets the operator positions of float multiplications
// that appear directly under an explicit conversion to a float type:
// Options.FMABlocked, or else computed from Options.TypesInfo.
func (p *Program) collectFMABlocks() {
	if p.opts.FMABlocked != nil {
		p.fmaBlocked = p.opts.FMABlocked
		return
	}
	p.fmaBlocked = FMABlocked(p.opts.GOARCH, p.files, p.infos)
}

// FMABlocked returns the operator positions of float multiplications that
// appear directly under an explicit conversion to a float type, for goarch.
// It reads the type checker's records, so the driver calls it before it
// clears them.
func FMABlocked(goarch string, files map[*types.Package][]*ast.File, infos map[*types.Package]*types.Info) map[token.Pos]bool {
	blocked := map[token.Pos]bool{}
	if goarch != "arm64" {
		return blocked
	}
	for pkg, pkgFiles := range files {
		info := infos[pkg]
		if info == nil {
			continue
		}
		for _, f := range pkgFiles {
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) != 1 {
					return true
				}
				tv, ok := info.Types[call.Fun]
				if !ok || !tv.IsType() || !isFloat(tv.Type) {
					return true
				}
				arg := ast.Unparen(call.Args[0])
				if be, ok := arg.(*ast.BinaryExpr); ok && be.Op == token.MUL {
					blocked[be.OpPos] = true
				}
				return true
			})
		}
	}
	return blocked
}

// findRounded sets fmaSides and fmaRounded from the debug references of
// fn: an expression whose value is not a call, under a call expression with
// one argument, is a conversion. A conversion that is an operand of + or -
// blocks fusion on that side of that operation only, as gc's rounding op
// does. A conversion elsewhere (q := float64(p)) blocks fusion of its value:
// a use of p itself in another add then does not fuse either, where gc
// fuses it. Packages in GOROOT have no debug references: their identity
// conversions of products are all directly around the product (FMABlocked).
func (f *funcGen) findRounded() {
	if f.m.p.opts.GOARCH != "arm64" {
		return
	}
	refs := map[ast.Expr]ssa.Value{}
	for _, b := range f.fn.Blocks {
		for _, instr := range b.Instrs {
			if d, ok := instr.(*ssa.DebugRef); ok && !d.IsAddr {
				refs[d.Expr] = d.X
			}
		}
	}
	conv := func(e ast.Expr) (*ast.CallExpr, ssa.Value) {
		c, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok || len(c.Args) != 1 {
			return nil, nil
		}
		v := refs[c]
		if v == nil || !isFloat(v.Type()) {
			return nil, nil
		}
		if _, call := v.(*ssa.Call); call {
			return nil, nil
		}
		return c, v
	}
	direct := map[*ast.CallExpr]bool{}
	for e, v := range refs {
		be, ok := e.(*ast.BinaryExpr)
		op, isOp := v.(*ssa.BinOp)
		if !ok || !isOp || (be.Op != token.ADD && be.Op != token.SUB) {
			continue
		}
		var sides [2]bool
		for i, x := range []ast.Expr{be.X, be.Y} {
			if c, _ := conv(x); c != nil {
				sides[i] = true
				direct[c] = true
			}
		}
		if sides != ([2]bool{}) {
			if f.fmaSides == nil {
				f.fmaSides = map[*ssa.BinOp][2]bool{}
			}
			f.fmaSides[op] = sides
		}
	}
	for e := range refs {
		c, ok := e.(*ast.CallExpr)
		if !ok || direct[c] {
			continue
		}
		if _, v := conv(c); v != nil {
			if f.fmaRounded == nil {
				f.fmaRounded = map[ssa.Value]bool{}
			}
			f.fmaRounded[v] = true
		}
	}
}

// fmaMul reports whether v is a fusable float multiplication of type t.
func (f *funcGen) fmaMul(v ssa.Value, t types.Type) (x, y ssa.Value, ok bool) {
	b, ok := v.(*ssa.BinOp)
	if !ok || b.Op != token.MUL || !types.Identical(b.Type(), t) || f.m.p.fmaBlocked[b.Pos()] || f.fmaRounded[b] {
		return nil, nil, false
	}
	// gc folds a product of constants (generic rules run before the arm64
	// fusion rules), so it is never fused.
	_, xc := b.X.(*ssa.Const)
	_, yc := b.Y.(*ssa.Const)
	if xc && yc {
		return nil, nil, false
	}
	return b.X, b.Y, true
}

// fmaNegMul reports whether v is -(x*y) (gc's FNMUL).
func (f *funcGen) fmaNegMul(v ssa.Value, t types.Type) (x, y ssa.Value, ok bool) {
	u, ok := v.(*ssa.UnOp)
	if !ok || u.Op != token.SUB {
		return nil, nil, false
	}
	return f.fmaMul(u.X, t)
}

// tryFMA emits a fused multiply-add for X op Y when gc would. rounded
// marks X and Y when they are explicit conversions (fmaSides).
func (f *funcGen) tryFMA(op token.Token, X, Y ssa.Value, t types.Type, rounded [2]bool) (string, bool) {
	if f.m.p.opts.GOARCH != "arm64" || !isFloat(t) || (op != token.ADD && op != token.SUB) || f.m.p.unfused(f.fn) {
		return "", false
	}
	vt := f.tm.valType(t)
	neg := func(v string) string { return f.op("llvm.fneg %s : %s", v, vt) }
	fma := func(x, y, z string) string {
		return f.op("llvm.intr.fma(%s, %s, %s) : (%s, %s, %s) -> %s", x, y, z, vt, vt, vt, vt)
	}
	ops := [2]ssa.Value{X, Y}
	// mul and negMul look at operand i, unless a conversion rounds it.
	mul := func(i int) (x, y ssa.Value, ok bool) {
		if rounded[i] {
			return nil, nil, false
		}
		return f.fmaMul(ops[i], t)
	}
	negMul := func(i int) (x, y ssa.Value, ok bool) {
		if rounded[i] {
			return nil, nil, false
		}
		return f.fmaNegMul(ops[i], t)
	}
	if op == token.ADD {
		// FADD is commutative: gc tries the multiplication as the second
		// operand first.
		for _, m := range []int{1, 0} {
			if x, y, ok := mul(m); ok {
				return fma(f.value(x), f.value(y), f.value(ops[1-m])), true // FMADD
			}
		}
		for _, m := range []int{1, 0} {
			if x, y, ok := negMul(m); ok {
				return fma(neg(f.value(x)), f.value(y), f.value(ops[1-m])), true // FMSUB: a - x*y
			}
		}
		return "", false
	}
	// X - Y, rules in gc's order.
	if x, y, ok := mul(1); ok {
		return fma(neg(f.value(x)), f.value(y), f.value(X)), true // FMSUB: a - x*y
	}
	if x, y, ok := mul(0); ok {
		return fma(f.value(x), f.value(y), neg(f.value(Y))), true // FNMSUB: x*y - a
	}
	if x, y, ok := negMul(1); ok {
		return fma(f.value(x), f.value(y), f.value(X)), true // FMADD: a - (-(x*y))
	}
	if x, y, ok := negMul(0); ok {
		return fma(neg(f.value(x)), f.value(y), neg(f.value(Y))), true // FNMADD: -(x*y) - a
	}
	return "", false
}
