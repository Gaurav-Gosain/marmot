package main

import (
	"context"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"strings"
	"testing"
)

// Run with -run '^$' -bench '^BenchmarkReduceSeeds$' -benchtime=1x.
// The default faults require an operation in a function whose result
// feeds println in main. The smaller generators exercise main directly.
// Neither line numbers nor generated names are matched.
type seedFault struct {
	seed  int64
	name  string
	match func(*ast.FuncDecl, *gotypes.Info) bool
}

func containsNode[T ast.Node](n ast.Node, test func(T) bool) bool {
	for node := range ast.Preorder(n) {
		if v, ok := node.(T); ok && test(v) {
			return true
		}
	}
	return false
}

func builtinCall(c *ast.CallExpr, name string, info *gotypes.Info) bool {
	id, ok := c.Fun.(*ast.Ident)
	return ok && info.Uses[id] == gotypes.Universe.Lookup(name)
}

var seedFaults = []seedFault{
	{1, "deferred-shift", func(f *ast.FuncDecl, _ *gotypes.Info) bool {
		return containsNode(f.Body, func(d *ast.DeferStmt) bool {
			return containsNode(d, func(e *ast.BinaryExpr) bool { return e.Op == token.SHR })
		})
	}},
	{2, "recover-named-result", func(f *ast.FuncDecl, i *gotypes.Info) bool {
		return f.Type.Results != nil && len(f.Type.Results.List) > 0 && len(f.Type.Results.List[0].Names) > 0 && containsNode(f.Body, func(d *ast.DeferStmt) bool {
			return containsNode(d, func(c *ast.CallExpr) bool { return builtinCall(c, "recover", i) })
		})
	}},
	{3, "append-make", func(f *ast.FuncDecl, i *gotypes.Info) bool {
		return containsNode(f.Body, func(c *ast.CallExpr) bool {
			return c.Ellipsis.IsValid() && builtinCall(c, "append", i) && containsNode(c, func(x *ast.CallExpr) bool {
				return builtinCall(x, "make", i)
			})
		})
	}},
	{4, "array-range-write", func(f *ast.FuncDecl, i *gotypes.Info) bool {
		return containsNode(f.Body, func(r *ast.RangeStmt) bool {
			id, ok := r.X.(*ast.Ident)
			if !ok {
				return false
			}
			if _, ok := i.TypeOf(id).Underlying().(*gotypes.Array); !ok {
				return false
			}
			return containsNode(r.Body, func(a *ast.AssignStmt) bool {
				x, ok := a.Lhs[0].(*ast.IndexExpr)
				if !ok {
					return false
				}
				y, ok := x.X.(*ast.Ident)
				return ok && i.Uses[y] == i.Uses[id]
			})
		})
	}},
	{5, "interface-call", func(f *ast.FuncDecl, i *gotypes.Info) bool {
		return containsNode(f.Body, func(c *ast.CallExpr) bool {
			s, ok := c.Fun.(*ast.SelectorExpr)
			return ok && i.Selections[s] != nil && gotypes.IsInterface(i.Selections[s].Recv())
		})
	}},
	{6, "range-struct-field", func(f *ast.FuncDecl, i *gotypes.Info) bool {
		return containsNode(f.Body, func(r *ast.RangeStmt) bool {
			x, ok := r.X.(*ast.SelectorExpr)
			return ok && i.Selections[x] != nil && i.Selections[x].Kind() == gotypes.FieldVal
		})
	}},
	{7, "loop-field-update", func(f *ast.FuncDecl, _ *gotypes.Info) bool {
		return containsNode(f.Body, func(loop *ast.ForStmt) bool {
			return containsNode(loop.Body, func(a *ast.AssignStmt) bool {
				_, ok := a.Lhs[0].(*ast.SelectorExpr)
				return ok && a.Tok == token.ADD_ASSIGN
			})
		})
	}},
	{8, "slice-to-string", func(f *ast.FuncDecl, i *gotypes.Info) bool {
		return containsNode(f.Body, func(c *ast.CallExpr) bool {
			if !i.Types[c.Fun].IsType() || !gotypes.Identical(i.TypeOf(c), gotypes.Typ[gotypes.String]) {
				return false
			}
			_, ok := i.TypeOf(c.Args[0]).Underlying().(*gotypes.Slice)
			return ok
		})
	}},
	{9, "string-to-slice", func(f *ast.FuncDecl, i *gotypes.Info) bool {
		return containsNode(f.Body, func(c *ast.CallExpr) bool {
			if !i.Types[c.Fun].IsType() || !gotypes.Identical(i.TypeOf(c.Args[0]), gotypes.Typ[gotypes.String]) {
				return false
			}
			_, ok := i.TypeOf(c).Underlying().(*gotypes.Slice)
			return ok
		})
	}},
	{10, "recursive-sum", func(f *ast.FuncDecl, i *gotypes.Info) bool {
		return containsNode(f.Body, func(b *ast.BinaryExpr) bool {
			if b.Op != token.ADD {
				return false
			}
			return containsNode(b, func(c *ast.CallExpr) bool {
				id, ok := c.Fun.(*ast.Ident)
				return ok && i.Uses[id] == i.Defs[f.Name]
			})
		})
	}},
	{11, "masked-index", func(f *ast.FuncDecl, _ *gotypes.Info) bool {
		return containsNode(f.Body, func(x *ast.IndexExpr) bool {
			b, ok := x.Index.(*ast.BinaryExpr)
			return ok && b.Op == token.AND
		})
	}},
	{12, "loop-stride", func(f *ast.FuncDecl, _ *gotypes.Info) bool {
		return containsNode(f.Body, func(r *ast.ForStmt) bool {
			a, ok := r.Post.(*ast.AssignStmt)
			return ok && a.Tok == token.ADD_ASSIGN
		})
	}},
}

var mainFaults = []seedFault{
	{13, "map-print", func(f *ast.FuncDecl, i *gotypes.Info) bool {
		return containsNode(f.Body, func(loop *ast.ForStmt) bool {
			return containsNode(loop.Body, func(c *ast.CallExpr) bool {
				return builtinCall(c, "println", i) && containsNode(c, func(x *ast.IndexExpr) bool {
					_, ok := i.TypeOf(x.X).Underlying().(*gotypes.Map)
					return ok
				})
			})
		})
	}},
	{14, "goroutine-send", func(f *ast.FuncDecl, _ *gotypes.Info) bool {
		return containsNode(f.Body, func(g *ast.GoStmt) bool {
			return containsNode(g, func(s *ast.SendStmt) bool { return true })
		})
	}},
	{15, "printed-shift", func(f *ast.FuncDecl, i *gotypes.Info) bool {
		shifted := map[gotypes.Object]bool{}
		for n := range ast.Preorder(f.Body) {
			switch x := n.(type) {
			case *ast.AssignStmt:
				if id, ok := x.Lhs[0].(*ast.Ident); ok && containsNode(x.Rhs[0], func(b *ast.BinaryExpr) bool {
					return b.Op == token.SHL || b.Op == token.SHR
				}) {
					shifted[i.ObjectOf(id)] = true
				}
			case *ast.CallExpr:
				if builtinCall(x, "println", i) && containsNode(x, func(id *ast.Ident) bool { return shifted[i.Uses[id]] }) {
					return true
				}
			}
		}
		return false
	}},
}

func (fault seedFault) detect(src string, imp gotypes.Importer) (nodes int, hit bool) {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "p.go", src, parser.SkipObjectResolution)
	if err != nil {
		return 0, false
	}
	info := &gotypes.Info{Types: map[ast.Expr]gotypes.TypeAndValue{}, Defs: map[*ast.Ident]gotypes.Object{}, Uses: map[*ast.Ident]gotypes.Object{}, Selections: map[*ast.SelectorExpr]*gotypes.Selection{}}
	cfg := gotypes.Config{Importer: imp}
	if _, err := cfg.Check("main", set, []*ast.File{file}, info); err != nil {
		return 0, false
	}
	var mainFn *ast.FuncDecl
	funcs := map[gotypes.Object]*ast.FuncDecl{}
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok {
			funcs[info.Defs[f.Name]] = f
			if f.Name.Name == "main" && f.Recv == nil {
				mainFn = f
			}
		}
	}
	if mainFn == nil {
		return 0, false
	}
	for range ast.Preorder(file) {
		nodes++
	}
	if !*flExt3 {
		return nodes, fault.match(mainFn, info)
	}
	hit = containsNode(mainFn.Body, func(p *ast.CallExpr) bool {
		return builtinCall(p, "println", info) && containsNode(p, func(c *ast.CallExpr) bool {
			id, ok := c.Fun.(*ast.Ident)
			if !ok {
				return false
			}
			f := funcs[info.Uses[id]]
			return f != nil && f.Body != nil && fault.match(f, info)
		})
	})
	return nodes, hit
}

func BenchmarkReduceSeeds(b *testing.B) {
	imp := importer.ForCompiler(token.NewFileSet(), "source", nil)
	ext2, ext3 := *flExt2, *flExt3
	defer func() { *flExt2, *flExt3 = ext2, ext3 }()
	for _, fault := range append(seedFaults, mainFaults...) {
		b.Run(fault.name, func(b *testing.B) {
			*flExt2, *flExt3 = fault.seed <= 12, fault.seed <= 12
			// Use the first seed with this shape before attempting any reduction.
			seed := fault.seed
			src := program(seed)
			for {
				if _, ok := fault.detect(src, imp); ok {
					break
				}
				seed++
				if seed > fault.seed+100 {
					b.Fatal("no matching seed")
				}
				src = program(seed)
			}
			b.ReportMetric(float64(seed), "seed")
			modes := []mode{{name: "dev"}, {name: "release"}}
			// The detector inspects the AST. It has no output stream on
			// which the reducer can verify a print marker.
			failure := compileError("synthetic fault").inMode(modes[1], interpResult{})
			for range b.N {
				checks := 0
				check := func(_ context.Context, candidate string, ms []mode) comparison {
					checks++
					if _, ok := fault.detect(candidate, imp); ok {
						return failure
					}
					return comparison{}
				}
				got, replay, note := reduce(src, modes, failure, check)
				nodes, ok := fault.detect(got, imp)
				if !ok || !failure.sameFailure(replay) {
					b.Fatalf("seed %d failed to replay: %s", seed, note)
				}
				// Exclude two confirmations and replay.
				b.ReportMetric(float64(checks-3), "checks")
				b.ReportMetric(float64(strings.Count(got, "\n")), "lines")
				b.ReportMetric(float64(nodes), "nodes")
				if note != "" {
					b.Log(note)
				}
			}
		})
	}
}
