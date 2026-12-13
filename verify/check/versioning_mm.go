package main

// versioning_mm.go: the min/max side of a Rule V report (-loops-bcv-minmax, Versioning.cpp
// mmRange; RuleV.lean, section "min/max of affine"). The value holds inner recurrences whose
// count varies in the loop. The checker rebuilds the lower and upper forms from the value's
// expression: adds and constant factors are pushed into smin/smax (mm_add_distrib,
// mm_scale_distrib), an inner recurrence {a,+,1} runs from a to end = a + count (last_bound;
// end must equal that polynomial), umin/umax of operands in [0, 2^61] are smin/smax
// (umin_nonneg). Every leaf of a form must be a reported leaf, checked like an affine side
// (Aff.Guard). The bounds follow by the interval rule (minmax_range) and must equal the reported
// mn and mx as trees. Guards: 0 <= count <= 2^60 (inner_word), each smin/smax operand in
// [-2^61, 2^61] and each umin/umax operand in [0, 2^61] (min_word). Adds and constant products
// need none (wrap_add, wrap_mul). Trusted: that an inner recurrence has the reported count (the
// decomposition, as for affine sides).

import "fmt"

// mmNF: a leaf (a polynomial) or an smin/smax of forms.
type mmNF struct {
	kind string // "leaf", "smin" or "smax"
	p    poly
	ops  []*mmNF
}

func nfLeaf(p poly) *mmNF { return &mmNF{kind: "leaf", p: p} }

func nfAdd(a, b *mmNF) *mmNF {
	if a.kind == "leaf" && b.kind == "leaf" {
		return nfLeaf(a.p.add(b.p, 1))
	}
	n, o := a, b
	if n.kind == "leaf" {
		n, o = b, a
	}
	r := &mmNF{kind: n.kind}
	for _, x := range n.ops {
		r.ops = append(r.ops, nfAdd(x, o))
	}
	return r
}

func nfScale(k int64, a *mmNF) *mmNF {
	if a.kind == "leaf" {
		return nfLeaf(constPoly(k).mul(a.p))
	}
	kind := a.kind
	if k < 0 {
		kind = map[string]string{"smin": "smax", "smax": "smin"}[kind]
	}
	r := &mmNF{kind: kind}
	for _, x := range a.ops {
		r.ops = append(r.ops, nfScale(k, x))
	}
	return r
}

func nfLeaves(a *mmNF) int {
	if a.kind == "leaf" {
		return 1
	}
	n := 0
	for _, x := range a.ops {
		n += nfLeaves(x)
	}
	return n
}

type mmState struct {
	c      *vChecker
	what   string
	m      *vMM
	byID   map[int]*vExpr
	leafMn map[string]poly
	leafMx map[string]poly
	bad    bool
}

func (s *mmState) fail(format string, a ...any) {
	s.bad = true
	s.c.fail(s.what+": "+format, a...)
}

// leaf: the reported leaf whose value is p; its range (Aff.Guard checked once).
func (s *mmState) leaf(p poly) (mn, mx poly, ok bool) {
	k := p.key()
	if mn, ok := s.leafMn[k]; ok {
		return mn, s.leafMx[k], true
	}
	for i, l := range s.m.Leaves {
		if s.c.p(l.Value).equal(p) {
			mn, mx, ok := s.c.side(fmt.Sprintf("%s leaf %d", s.what, i), l.Side)
			if !ok || mn == nil {
				s.fail("leaf %d is not an affine or invariant side", i)
				return nil, nil, false
			}
			s.leafMn[k], s.leafMx[k] = mn, mx
			return mn, mx, true
		}
	}
	s.fail("no reported leaf for %s", s.c.show(p))
	return nil, nil, false
}

// eval: the lower (upper = false) or upper bound of a form, as a form over leaf bounds
// (minmax_range: mn smin = smin of mn, mx smin = smin of mx, and the same for smax).
func (s *mmState) eval(f *mmNF, upper bool) *mmNF {
	if f.kind == "leaf" {
		mn, mx, ok := s.leaf(f.p)
		if !ok {
			return nfLeaf(poly{})
		}
		if upper {
			return nfLeaf(mx)
		}
		return nfLeaf(mn)
	}
	r := &mmNF{kind: f.kind}
	for _, x := range f.ops {
		r.ops = append(r.ops, s.eval(x, upper))
	}
	return r
}

// flat: the operands of a form after merging nested min/max of the same kind, folding
// constants and dropping duplicates (as ScalarEvolution's smin/smax do).
func flatNF(f *mmNF) []*mmNF {
	if f.kind == "leaf" {
		return []*mmNF{f}
	}
	var out []*mmNF
	var walk func(x *mmNF)
	walk = func(x *mmNF) {
		if x.kind == f.kind {
			for _, y := range x.ops {
				walk(y)
			}
			return
		}
		out = append(out, x)
	}
	walk(f)
	var consts []int64
	seen := map[string]bool{}
	var res []*mmNF
	for _, x := range out {
		if x.kind == "leaf" {
			if k, ok := x.p.constant(); ok {
				consts = append(consts, k)
				continue
			}
			if seen[x.p.key()] {
				continue
			}
			seen[x.p.key()] = true
		}
		res = append(res, x)
	}
	if len(consts) > 0 {
		k := consts[0]
		for _, v := range consts[1:] {
			if (f.kind == "smin") == (v < k) {
				k = v
			}
		}
		res = append(res, nfLeaf(constPoly(k)))
	}
	return res
}

// flatExpr: the operands of expr id under nested smin/smax of kind.
func (s *mmState) flatExpr(id int, kind string) []int {
	e := s.byID[id]
	if e != nil && e.Op == "other" && e.Kind == kind {
		var out []int
		for _, a := range e.Args {
			out = append(out, s.flatExpr(a, kind)...)
		}
		return out
	}
	return []int{id}
}

// match: expr id is the form want.
func (s *mmState) match(id int, want *mmNF) bool {
	ws := flatNF(want)
	if len(ws) == 1 && (ws[0].kind == "leaf" || want.kind == "leaf") {
		if ws[0].kind == "leaf" {
			return s.c.p(id).equal(ws[0].p)
		}
		return s.match(id, ws[0])
	}
	if len(ws) == 1 {
		return s.match(id, ws[0])
	}
	es := s.flatExpr(id, want.kind)
	if len(es) != len(ws) {
		return false
	}
	used := make([]bool, len(es))
	for _, w := range ws {
		found := false
		for j, e := range es {
			if !used[j] && s.match(e, w) {
				used[j], found = true, true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// need: a guard "e pred k" with e an expr matching the form want.
func (s *mmState) need(what, pred string, want *mmNF, k int64) {
	if f := flatNF(want); len(f) == 1 && f[0].kind == "leaf" {
		s.c.need(s.what+" "+what, pred, f[0].p, constPoly(k))
		return
	}
	for i, cd := range s.c.l.Conds {
		p, l, r := cd.Pred, cd.Lhs, cd.Rhs
		switch p {
		case "sgt":
			p, l, r = "slt", r, l
		case "sge":
			p, l, r = "sle", r, l
		}
		// want pred k as "x sle k" (upper) or "k sle x" (lower)
		var x, kid int
		switch {
		case pred == "sle" && p == "sle":
			x, kid = l, r
		case pred == "sge" && p == "sle":
			x, kid = r, l
		default:
			continue
		}
		if !s.c.p(kid).equal(constPoly(k)) || !s.match(x, want) {
			continue
		}
		s.c.used[i] = true
		if s.c.known[i] {
			s.c.Trusted++
		}
		if by, ok := s.c.prune[i]; ok && !s.c.implies(by, i) {
			s.fail("%s: cond %d is pruned, but cond %d does not imply it", what, i, by)
		}
		return
	}
	s.fail("%s: no guard %s %d on the min/max bound", what, pred, k)
}

// bound: guards least <= mn(lo) and mx(hi) <= most.
func (s *mmState) bound(what string, lo, hi *mmNF, least, most int64) {
	s.need(what+" (lower)", "sge", s.eval(lo, false), least)
	s.need(what+" (upper)", "sle", s.eval(hi, true), most)
}

// forms: the lower and upper forms of expr id; derived reports an inner recurrence or a
// min/max inside.
func (s *mmState) forms(id, depth int) (lo, hi *mmNF, derived bool) {
	if depth > 40 || s.bad {
		if !s.bad {
			s.fail("expression too deep")
		}
		return nfLeaf(poly{}), nfLeaf(poly{}), false
	}
	p := s.c.p(id)
	for _, l := range s.m.Leaves {
		if s.c.p(l.Value).equal(p) {
			return nfLeaf(p), nfLeaf(p), false
		}
	}
	e := s.byID[id]
	if e == nil {
		s.fail("expr %d is not defined", id)
		return nfLeaf(p), nfLeaf(p), false
	}
	switch {
	case e.Op == "add":
		for i, a := range e.Args {
			ol, oh, d := s.forms(a, depth+1)
			if i == 0 {
				lo, hi = ol, oh
			} else {
				lo, hi = nfAdd(lo, ol), nfAdd(hi, oh)
			}
			derived = derived || d
		}
		return lo, hi, derived
	case e.Op == "mul":
		if len(e.Args) != 2 {
			return nfLeaf(p), nfLeaf(p), false
		}
		ol, oh, d := s.forms(e.Args[1], depth+1)
		if !d {
			return nfLeaf(p), nfLeaf(p), false
		}
		k, ok := s.c.p(e.Args[0]).constant()
		if !ok {
			s.fail("product %d: not a constant times a min/max form", id)
			return nfLeaf(p), nfLeaf(p), false
		}
		if k < 0 {
			ol, oh = oh, ol
		}
		return nfScale(k, ol), nfScale(k, oh), true
	case e.Op == "other" && (e.Kind == "smin" || e.Kind == "smax" || e.Kind == "umin" || e.Kind == "umax"):
		kind := map[string]string{"smin": "smin", "umin": "smin", "smax": "smax", "umax": "smax"}[e.Kind]
		lo, hi = &mmNF{kind: kind}, &mmNF{kind: kind}
		for _, a := range e.Args {
			ol, oh, _ := s.forms(a, depth+1)
			if e.Kind[0] == 'u' {
				s.bound(fmt.Sprintf("%s operand %d (umin_nonneg)", e.Kind, a), ol, oh, 0, vT61)
			} else {
				s.bound(fmt.Sprintf("%s operand %d (min_word)", e.Kind, a), ol, oh, -vT61, vT61)
			}
			lo.ops = append(lo.ops, ol)
			hi.ops = append(hi.ops, oh)
		}
		return lo, hi, true
	case e.Op == "other" && e.Kind == "addrec":
		for _, in := range s.m.Inner {
			if in.Rec != id && !s.c.p(in.Rec).equal(p) {
				continue
			}
			if len(e.Args) != 2 {
				s.fail("inner recurrence %d: not affine", id)
				break
			}
			step, ok := s.c.p(e.Args[1]).constant()
			if !ok || (step != 1 && step != -1) {
				s.fail("inner recurrence %d: step is not 1 or -1", id)
				break
			}
			a, cnt, end := s.c.p(e.Args[0]), s.c.p(in.Count), s.c.p(in.End)
			if !end.equal(a.add(constPoly(step).mul(cnt), 1)) {
				s.fail("inner recurrence %d: end is not start + step*count (last_bound)", id)
				break
			}
			cl, ch, _ := s.forms(in.Count, depth+1)
			s.bound(fmt.Sprintf("inner recurrence %d count (inner_word)", id), cl, ch, 0, vT60)
			al, ah, _ := s.forms(e.Args[0], depth+1)
			el, eh, _ := s.forms(in.End, depth+1)
			if step == 1 {
				return al, eh, true
			}
			return el, ah, true
		}
	}
	return nfLeaf(p), nfLeaf(p), false
}

func (c *vChecker) mmSide(what string, m *vMM) (mn, mx poly, ok bool) {
	s := &mmState{c: c, what: what + " (min/max)", m: m, byID: map[int]*vExpr{}, leafMn: map[string]poly{}, leafMx: map[string]poly{}}
	for i := range c.l.Exprs {
		s.byID[c.l.Exprs[i].ID] = &c.l.Exprs[i]
	}
	if len(m.Inner) == 0 {
		s.fail("no inner recurrence")
		return nil, nil, false
	}
	lo, hi, _ := s.forms(m.Value, 0)
	if nfLeaves(lo) > 64 || nfLeaves(hi) > 64 {
		s.fail("too many leaves")
		return nil, nil, false
	}
	wantMn, wantMx := s.eval(lo, false), s.eval(hi, true)
	if !s.bad && (!s.match(m.Mn, wantMn) || !s.match(m.Mx, wantMx)) {
		s.fail("mn and mx do not follow from the leaves by the interval rule (minmax_range)")
	}
	if s.bad {
		return nil, nil, false
	}
	return c.p(m.Mn), c.p(m.Mx), true
}
