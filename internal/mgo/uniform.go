package mgo

import (
	"go/ast"
	"go/token"
	"go/types"
)

// The uniformity check of t.Barrier(). WGSL allows workgroupBarrier only
// in uniform control flow: every thread of the workgroup must reach it, so
// no condition before it may depend on the thread. The check follows the
// WGSL rules, and is stricter where they track more: it marks a variable
// non-uniform for the whole kernel when any assignment to it is.
//
// Non-uniform values: t.Local and t.Global, reads of a slice parameter
// that the kernel writes (WGSL read_write storage), reads of shared
// variables, and variables assigned a non-uniform value or assigned in
// non-uniform control flow. Uniform values: constants, the scalar
// parameters, t.Group, t.GroupSize and t.Grid, lengths of slices, and
// reads of slice parameters the kernel only reads.
//
// Control flow is non-uniform inside an if or for whose condition is
// non-uniform, after a return, break or continue in such a branch, and
// after a for whose condition is non-uniform.

type uniformity struct {
	g      *wgslGen
	nonUni map[types.Object]bool
	report bool
}

// checkUniform reports each t.Barrier() of the kernel body that may run
// in non-uniform control flow.
func (g *wgslGen) checkUniform(body []ast.Stmt) {
	if !g.barrier {
		return
	}
	u := &uniformity{g: g, nonUni: map[types.Object]bool{}}
	for {
		n := len(u.nonUni)
		u.block(body, false)
		if len(u.nonUni) == n {
			break
		}
	}
	u.report = true
	u.block(body, false)
}

// block walks list in control flow that is non-uniform when nu is set,
// and returns whether the flow after it is.
func (u *uniformity) block(list []ast.Stmt, nu bool) bool {
	for _, s := range list {
		nu = u.stmt(s, nu)
	}
	return nu
}

func (u *uniformity) stmt(s ast.Stmt, nu bool) bool {
	switch s := s.(type) {
	case *ast.BlockStmt:
		return u.block(s.List, nu)
	case *ast.AssignStmt:
		for i, l := range s.Lhs {
			v := nu
			if len(s.Rhs) == len(s.Lhs) {
				v = v || u.expr(s.Rhs[i])
			} else {
				for _, r := range s.Rhs {
					v = v || u.expr(r)
				}
			}
			if s.Tok != token.ASSIGN && s.Tok != token.DEFINE {
				v = v || u.expr(l) // x op= y reads x
			}
			u.assign(l, v)
		}
	case *ast.IncDecStmt:
		u.assign(s.X, nu || u.expr(s.X))
	case *ast.DeclStmt:
		if gd, ok := s.Decl.(*ast.GenDecl); ok {
			for _, sp := range gd.Specs {
				vs, ok := sp.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, id := range vs.Names {
					v := nu
					if i < len(vs.Values) {
						v = v || u.expr(vs.Values[i])
					}
					u.assign(id, v)
				}
			}
		}
	case *ast.IfStmt:
		if s.Init != nil {
			nu = u.stmt(s.Init, nu)
		}
		// The flow after the if is non-uniform when a branch jumps out
		// (return, break, continue) where its flow is non-uniform.
		c := nu || u.expr(s.Cond)
		after := nu || u.block(s.Body.List, c) && jumps(s.Body)
		if s.Else != nil {
			after = u.stmt(s.Else, c) && jumps(s.Else) || after
		}
		return after
	case *ast.ForStmt:
		if s.Init != nil {
			nu = u.stmt(s.Init, nu)
		}
		c := nu
		if s.Cond != nil {
			c = c || u.expr(s.Cond)
		}
		after := u.block(s.Body.List, c)
		if s.Post != nil {
			after = u.stmt(s.Post, after)
		}
		return nu || c || after
	case *ast.RangeStmt:
		c := nu || u.expr(s.X)
		if s.Key != nil {
			u.assign(s.Key, c)
		}
		return nu || c || u.block(s.Body.List, c)
	case *ast.ExprStmt:
		if u.g.isBarrier(s.X) && nu && u.report {
			u.g.barrierError(s)
		}
		u.expr(s.X)
	}
	return nu
}

// jumps reports whether s has a return, break or continue: in a
// non-uniform branch, it makes the flow after the branch non-uniform.
func jumps(s ast.Node) bool {
	found := false
	ast.Inspect(s, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.ReturnStmt, *ast.BranchStmt:
			found = true
		}
		return !found
	})
	return found
}

// assign marks the variable under l non-uniform when v is set.
func (u *uniformity) assign(l ast.Expr, v bool) {
	for {
		switch x := l.(type) {
		case *ast.IndexExpr:
			l = x.X
			continue
		case *ast.ParenExpr:
			l = x.X
			continue
		case *ast.Ident:
			obj := u.g.info.Defs[x]
			if obj == nil {
				obj = u.g.info.Uses[x]
			}
			if v && obj != nil {
				u.nonUni[obj] = true
			}
		}
		return
	}
}

// expr reports whether e may differ between the threads of a block.
func (u *uniformity) expr(e ast.Expr) bool {
	if e == nil {
		return false
	}
	if tv, ok := u.g.info.Types[e]; ok && tv.Value != nil {
		return false
	}
	switch x := e.(type) {
	case *ast.ParenExpr:
		return u.expr(x.X)
	case *ast.Ident:
		obj := u.g.info.Uses[x]
		if p := u.g.params[obj]; p != nil {
			return false // a scalar parameter, or a slice whose length is read
		}
		if n, ok := u.g.names[obj]; ok && len(n) > 2 && n[:2] == "w_" {
			return true // a shared variable
		}
		return u.nonUni[obj]
	case *ast.SelectorExpr:
		if inner, ok := x.X.(*ast.SelectorExpr); ok {
			switch inner.Sel.Name {
			case "Local", "Global":
				return true
			}
			return false
		}
		return u.expr(x.X)
	case *ast.IndexExpr:
		if id, ok := ast.Unparen(x.X).(*ast.Ident); ok {
			if p := u.g.params[u.g.info.Uses[id]]; p != nil && p.elem != "" {
				return p.written || u.expr(x.Index)
			}
		}
		return u.expr(x.X) || u.expr(x.Index)
	case *ast.UnaryExpr:
		return u.expr(x.X)
	case *ast.BinaryExpr:
		return u.expr(x.X) || u.expr(x.Y)
	case *ast.CallExpr:
		v := false
		for _, a := range x.Args {
			v = u.expr(a) || v
		}
		return v
	}
	return false
}
