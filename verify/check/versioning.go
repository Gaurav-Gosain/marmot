package main

// versioning.go: checks a Rule V report (-loops-version-report, Versioning.cpp) against
// verify/lean/RuleV.lean. For every check the fast copy drops, it re-derives the guards the
// theorems need (Aff.Guard: term limits by const_step_ok and sym_step_ok, at most 4 terms, lo and
// hi in [-2^61, 2^61]; mn and mx from lo, hi and the coefficient; Stay.pre, Stay.preD for equal
// steps, nil_sound) and finds each among the conds the pass emitted. SCEVs are compared as
// polynomials over opaque symbols with coefficients mod 2^64, so the canonical forms of
// ScalarEvolution do not matter. Trusted: the decomposition itself, SCEV's sign facts, the SCEV
// predicates, and SCEVExpander. See verify/README.md (row V).

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"os"
	"sort"
	"strings"
)

type vExpr struct {
	ID   int    `json:"id"`
	Op   string `json:"op"`
	V    string `json:"v"`
	Text string `json:"text"`
	Kind string `json:"kind"`
	Args []int  `json:"args"`
}

type vTerm struct {
	Step    int    `json:"step"`
	Count   int    `json:"count"`
	Sign    string `json:"sign"`
	Checked *int   `json:"checked"` // sign check: the step the run time cond tests (before constant scaling)
}

type vAff struct {
	Value    int     `json:"value"`
	Lo       int     `json:"lo"`
	Hi       int     `json:"hi"`
	Coef     int     `json:"coef"`
	CoefSign string  `json:"coefSign"`
	Terms    []vTerm `json:"terms"`
	Mn       int     `json:"mn"`
	Mx       int     `json:"mx"`
}

type vSide struct {
	Inv  *int  `json:"inv"`
	Load *int  `json:"load"`
	Aff  *vAff `json:"aff"`
	MM   *vMM  `json:"mm"`
}

// vMM: a side bounded by min/max of affine leaves (-loops-bcv-minmax). Inner lists the inner
// recurrences {a,+,s} (s = 1 or -1) whose latch count varies in the loop: end = a + s*count.
type vMM struct {
	Value  int `json:"value"`
	Mn     int `json:"mn"`
	Mx     int `json:"mx"`
	Leaves []struct {
		Value int    `json:"value"`
		Side  *vSide `json:"side"`
	} `json:"leaves"`
	Inner []struct {
		Rec   int `json:"rec"`
		Count int `json:"count"`
		End   int `json:"end"`
	} `json:"inner"`
}

type vCheck struct {
	Br        string `json:"br"`
	Panic     string `json:"panic"`
	Kind      string `json:"kind"`
	X         *vSide `json:"x"`
	Y         *vSide `json:"y"`
	D         *int   `json:"d"`
	Stay      string `json:"stay"` // stride only: slt, sle, ult, ule or ne
	Conds     []int  `json:"conds"`
	LoadConds []int  `json:"loadConds"`
	Growth    bool   `json:"growth"` // an append growth branch: not a panic exit
}

// vLatch: the latch tests s + (k+1)*step < n (signed); btc = (n - s + step - 1) /u step - 1
type vLatch struct {
	Start int   `json:"start"`
	N     int   `json:"n"`
	Step  int64 `json:"step"`
}

type vCond struct {
	Pred string `json:"pred"`
	Lhs  int    `json:"lhs"`
	Rhs  int    `json:"rhs"`
}

type vLoadCond struct {
	Pred     string `json:"pred"`
	Other    int    `json:"other"`
	Load     int    `json:"load"`
	UseMax   bool   `json:"useMax"`
	LoadLeft bool   `json:"loadLeft"`
}

type VLoop struct {
	Func      string      `json:"func"`
	Loop      string      `json:"loop"`
	Exprs     []vExpr     `json:"exprs"`
	Btc       int         `json:"btc"`
	Latch     *vLatch     `json:"latch"` // a derived latch count (deriveLatchCount), else btc is SCEV's
	Checks    []vCheck    `json:"checks"`
	Conds     []vCond     `json:"conds"`
	LoadConds []vLoadCond `json:"loadConds"`
	Pruned    []struct {
		Cond int `json:"cond"`
		By   int `json:"by"`
	} `json:"pruned"`
	Known  []int    `json:"known"` // conds ScalarEvolution proved (trusted), not in the run time guard
	Preds  []string `json:"preds"`
	Panics struct {
		Original int `json:"original"`
		Fast     int `json:"fast"`
	} `json:"panics"`
}

// ---- polynomials mod 2^64 ----

// poly: monomial (sorted symbol keys joined by "*", "" for the constant) -> coefficient
type poly map[string]uint64

func (p poly) add(q poly, sign uint64) poly {
	r := poly{}
	for k, v := range p {
		r[k] = v
	}
	for k, v := range q {
		r[k] += sign * v
		if r[k] == 0 {
			delete(r, k)
		}
	}
	return r
}

func (p poly) mul(q poly) poly {
	r := poly{}
	for a, x := range p {
		for b, y := range q {
			var syms []string
			if a != "" {
				syms = append(syms, strings.Split(a, "*")...)
			}
			if b != "" {
				syms = append(syms, strings.Split(b, "*")...)
			}
			sort.Strings(syms)
			k := strings.Join(syms, "*")
			r[k] += x * y
			if r[k] == 0 {
				delete(r, k)
			}
		}
	}
	return r
}

func (p poly) key() string {
	ks := make([]string, 0, len(p))
	for k := range p {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	var b strings.Builder
	for _, k := range ks {
		fmt.Fprintf(&b, "%d[%s]+", p[k], k)
	}
	return b.String()
}

func (p poly) equal(q poly) bool { return len(p.add(q, ^uint64(0))) == 0 }

// constant: the polynomial is c (as a signed word)
func (p poly) constant() (int64, bool) {
	for k := range p {
		if k != "" {
			return 0, false
		}
	}
	return int64(p[""]), true
}

func constPoly(c int64) poly {
	if c == 0 {
		return poly{}
	}
	return poly{"": uint64(c)}
}

type vChecker struct {
	l     *VLoop
	polys map[int]poly
	bad   []string
	used  map[int]bool
	prune map[int]int
	known map[int]bool
	// Trusted counts the required guards satisfied by a SCEV proof (known) instead of a run time cond
	Trusted int
}

func (c *vChecker) fail(format string, a ...any) {
	c.bad = append(c.bad, c.l.Func+" "+c.l.Loop+": "+fmt.Sprintf(format, a...))
}

func (c *vChecker) build() error {
	byID := map[int]*vExpr{}
	for i := range c.l.Exprs {
		byID[c.l.Exprs[i].ID] = &c.l.Exprs[i]
	}
	var get func(id int, depth int) (poly, error)
	get = func(id int, depth int) (poly, error) {
		if p, ok := c.polys[id]; ok {
			return p, nil
		}
		e := byID[id]
		if e == nil {
			return nil, fmt.Errorf("expr %d is not defined", id)
		}
		if depth > 200 {
			return nil, fmt.Errorf("expr %d: too deep (a cycle?)", id)
		}
		var p poly
		switch e.Op {
		case "const":
			v, ok := new(big.Int).SetString(e.V, 10)
			if !ok {
				return nil, fmt.Errorf("expr %d: bad constant %q", id, e.V)
			}
			v.And(v, new(big.Int).SetUint64(^uint64(0))) // mod 2^64 (two's complement for negatives)
			p = poly{}
			if u := v.Uint64(); u != 0 {
				p[""] = u
			}
		case "sym":
			p = poly{"sym:" + e.Text: 1}
		case "add", "mul":
			if len(e.Args) == 0 {
				return nil, fmt.Errorf("expr %d: %s without operands", id, e.Op)
			}
			for i, a := range e.Args {
				q, err := get(a, depth+1)
				if err != nil {
					return nil, err
				}
				switch {
				case i == 0:
					p = q
				case e.Op == "add":
					p = p.add(q, 1)
				default:
					p = p.mul(q)
				}
			}
		case "other":
			if e.Kind == "addrec" && len(e.Args) == 2 {
				// An affine add recurrence {a,+,b}<L> is a + b*k_L, k_L the iteration of L
				// (mod 2^64, as SCEV's recurrences are), so recurrences of an outer loop in
				// lo, hi, mn and mx cancel as they do in the pass.
				if i := strings.LastIndex(e.Text, "<%"); i >= 0 && strings.HasSuffix(e.Text, ">") {
					a, err := get(e.Args[0], depth+1)
					if err != nil {
						return nil, err
					}
					b, err := get(e.Args[1], depth+1)
					if err != nil {
						return nil, err
					}
					k := poly{"iter:" + strings.ReplaceAll(e.Text[i+1:len(e.Text)-1], "*", "·"): 1}
					p = a.add(b.mul(k), 1)
					break
				}
			}
			var ks []string
			for _, a := range e.Args {
				q, err := get(a, depth+1)
				if err != nil {
					return nil, err
				}
				ks = append(ks, q.key())
			}
			k := "other:" + e.Kind + ":" + e.Text + "(" + strings.Join(ks, ",") + ")"
			p = poly{strings.ReplaceAll(k, "*", "·"): 1}
		default:
			return nil, fmt.Errorf("expr %d: unknown op %q", id, e.Op)
		}
		c.polys[id] = p
		return p, nil
	}
	for id := range byID {
		if _, err := get(id, 0); err != nil {
			return err
		}
	}
	return nil
}

func (c *vChecker) p(id int) poly {
	p, ok := c.polys[id]
	if !ok {
		c.fail("expr %d is not defined", id)
		return poly{}
	}
	return p
}

// normalized compare: x pred y with pred in slt, sle, ult, ule, eq, ne
func normCond(pred string, l, r poly) (string, poly, poly) {
	switch pred {
	case "sgt":
		return "slt", r, l
	case "sge":
		return "sle", r, l
	case "ugt":
		return "ult", r, l
	case "uge":
		return "ule", r, l
	}
	return pred, l, r
}

func (c *vChecker) show(p poly) string {
	if v, ok := p.constant(); ok {
		return fmt.Sprint(v)
	}
	return p.key()
}

// need: a guard "l pred r" the theorem needs; it must be an emitted cond (or a pruned one whose
// "by" cond implies it)
func (c *vChecker) need(what, pred string, l, r poly) {
	np, nl, nr := normCond(pred, l, r)
	for i, cd := range c.l.Conds {
		cp, cl, cr := normCond(cd.Pred, c.p(cd.Lhs), c.p(cd.Rhs))
		if cp == np && cl.equal(nl) && cr.equal(nr) {
			c.used[i] = true
			if c.known[i] {
				c.Trusted++
			}
			if by, ok := c.prune[i]; ok {
				if !c.implies(by, i) {
					c.fail("%s: cond %d is pruned, but cond %d does not imply it", what, i, by)
				}
			}
			return
		}
	}
	c.fail("%s: no guard %s %s %s", what, c.show(nl), np, c.show(nr))
}

// bound: a cond as "e pred k" with k a constant and pred one of sle, ule (upper) or the
// lower forms; returns the expr, whether it is an upper bound, signedness and the constant
func (c *vChecker) bound(i int) (poly, bool, bool, int64, bool) {
	cd := c.l.Conds[i]
	pred, l, r := cd.Pred, c.p(cd.Lhs), c.p(cd.Rhs)
	// strict forms as non-strict ones on the next value (no wrap: the constants are far from the ends)
	if k, ok := r.constant(); ok && k != math.MinInt64 && k != math.MaxInt64 {
		switch pred {
		case "slt":
			return l, true, true, k - 1, true
		case "sgt":
			return l, false, true, k + 1, true
		}
	}
	if k, ok := l.constant(); ok && k != math.MinInt64 && k != math.MaxInt64 {
		switch pred {
		case "slt":
			return r, false, true, k + 1, true
		case "sgt":
			return r, true, true, k - 1, true
		}
	}
	if k, ok := r.constant(); ok {
		switch pred {
		case "sle":
			return l, true, true, k, true
		case "ule":
			return l, true, false, k, true
		case "sge":
			return l, false, true, k, true
		case "uge":
			return l, false, false, k, true
		}
	}
	if k, ok := l.constant(); ok {
		switch pred {
		case "sle":
			return r, false, true, k, true
		case "ule":
			return r, false, false, k, true
		case "sge":
			return r, true, true, k, true
		case "uge":
			return r, true, false, k, true
		}
	}
	return nil, false, false, 0, false
}

// implies: cond a implies cond b, both constant bounds on the same expression
func (c *vChecker) implies(a, b int) bool {
	if a < 0 || a >= len(c.l.Conds) || a == b {
		return false
	}
	// a pruned implier must itself be implied by its own by (transitivity), without cycles
	for n, x := 0, a; ; n++ {
		by, pruned := c.prune[x]
		if !pruned {
			break
		}
		if n > len(c.l.Conds) || !c.implies1(by, x) {
			return false
		}
		x = by
	}
	return c.implies1(a, b)
}

// implies1: cond a implies cond b, both constant bounds on the same expression
func (c *vChecker) implies1(a, b int) bool {
	if a < 0 || a >= len(c.l.Conds) || a == b {
		return false
	}
	ea, ua, sa, ka, oka := c.bound(a)
	eb, ub, sb, kb, okb := c.bound(b)
	if !oka || !okb || !ea.equal(eb) || ua != ub || sa != sb {
		return false
	}
	less := func(x, y int64) bool {
		if sa {
			return x <= y
		}
		return uint64(x) <= uint64(y)
	}
	if ua {
		return less(ka, kb) // e <= ka <= kb
	}
	return less(kb, ka) // e >= ka >= kb
}

const (
	vT60 = int64(1) << 60
	vT61 = int64(1) << 61
	vT30 = int64(1) << 30
)

// side: the guards of Aff.Guard (and the range rules) for an affine side; returns mn and mx
func (c *vChecker) side(what string, s *vSide) (mn, mx poly, ok bool) {
	switch {
	case s == nil:
		c.fail("%s: no side", what)
		return nil, nil, false
	case s.Inv != nil:
		v := c.p(*s.Inv)
		return v, v, true
	case s.Load != nil:
		return nil, nil, true
	case s.MM != nil:
		return c.mmSide(what, s.MM)
	case s.Aff == nil:
		c.fail("%s: empty side", what)
		return nil, nil, false
	}
	a := s.Aff
	lo, hi, coef := c.p(a.Lo), c.p(a.Hi), c.p(a.Coef)
	var btc poly
	if c.l.Btc >= 0 {
		btc = c.p(c.l.Btc)
	} else if len(coef) != 0 {
		c.fail("%s: the latch count is not computable (btc -1), but the side has a coefficient", what)
		return nil, nil, false
	}
	terms := a.Terms
	inner := terms
	if len(coef) != 0 {
		if len(terms) == 0 || !c.p(terms[len(terms)-1].Step).equal(coef) || !c.p(terms[len(terms)-1].Count).equal(btc) {
			c.fail("%s: the last term is not (coef, btc)", what)
			return nil, nil, false
		}
		inner = terms[:len(terms)-1]
	}
	if len(terms) > 4 {
		c.fail("%s: %d terms, at most 4", what, len(terms))
	}
	for i, t := range terms {
		step, count := c.p(t.Step), c.p(t.Count)
		tw := fmt.Sprintf("%s term %d", what, i)
		if k, isConst := step.constant(); isConst {
			if k == 0 {
				continue
			}
			ak := k
			if ak < 0 {
				ak = -ak
			}
			if ak <= 0 || ak > vT60 {
				c.fail("%s: constant step %d is above 2^60", tw, k)
				continue
			}
			c.need(tw+" (const_step_ok)", "ule", count, constPoly(vT60/ak))
		} else {
			c.need(tw+" (sym_step_ok)", "sle", step, constPoly(vT30))
			c.need(tw+" (sym_step_ok)", "sge", step, constPoly(-vT30))
			c.need(tw+" (sym_step_ok)", "ule", count, constPoly(vT30))
		}
	}
	// lo and hi are b + sumLo and b + sumHi: hi - lo is the sum of |step * count|
	span := poly{}
	for i, t := range inner {
		sc := c.p(t.Step).mul(c.p(t.Count))
		switch t.Sign {
		case "nonneg":
			span = span.add(sc, 1)
		case "check":
			span = span.add(sc, 1)
			st := c.p(t.Step)
			if t.Checked != nil {
				st = c.p(*t.Checked)
			}
			c.need(fmt.Sprintf("%s term %d (sign check)", what, i), "sge", st, constPoly(0))
		case "nonpos":
			span = span.add(sc, ^uint64(0))
		default:
			c.fail("%s term %d: unknown sign %q", what, i, t.Sign)
		}
	}
	if !hi.add(lo, ^uint64(0)).equal(span) {
		c.fail("%s: hi - lo is not the sum of the inner terms' ranges", what)
	}
	for _, v := range []struct {
		n string
		p poly
	}{{"lo", lo}, {"hi", hi}} {
		c.need(what+" ("+v.n+" <= 2^61)", "sle", v.p, constPoly(vT61))
		c.need(what+" ("+v.n+" >= -2^61)", "sge", v.p, constPoly(-vT61))
	}
	wantMn, wantMx := lo, hi
	ext := coef.mul(btc)
	switch a.CoefSign {
	case "zero":
		if len(coef) != 0 {
			c.fail("%s: coefSign zero with a nonzero coef", what)
		}
	case "pos":
		wantMx = hi.add(ext, 1)
	case "neg":
		wantMn = lo.add(ext, 1)
	case "rtsign":
		c.need(what+" (rtsign)", "sge", coef, constPoly(1))
		c.need(what+" (rtsign)", "sle", coef, constPoly(vT30))
		c.need(what+" (rtsign)", "ule", btc, constPoly(vT30))
		wantMx = hi.add(ext, 1)
	default:
		c.fail("%s: unknown coefSign %q", what, a.CoefSign)
	}
	if !c.p(a.Mn).equal(wantMn) || !c.p(a.Mx).equal(wantMx) {
		c.fail("%s: mn and mx do not follow from lo, hi and coef (%s)", what, a.CoefSign)
	}
	return c.p(a.Mn), c.p(a.Mx), true
}

func (c *vChecker) needLoad(what string, ch vCheck, pred string, other poly, load int, useMax, loadLeft bool) {
	for _, i := range ch.LoadConds {
		if i < 0 || i >= len(c.l.LoadConds) {
			continue
		}
		lc := c.l.LoadConds[i]
		if lc.Pred == pred && lc.Load == load && lc.UseMax == useMax && lc.LoadLeft == loadLeft && c.p(lc.Other).equal(other) {
			return
		}
	}
	c.fail("%s: no load guard %s on load %d (useMax %v, loadLeft %v)", what, pred, load, useMax, loadLeft)
}

func (c *vChecker) check(i int, ch vCheck) {
	what := fmt.Sprintf("check %d (%s, %s)", i, ch.Br, ch.Kind)
	switch ch.Kind {
	case "nil", "nez":
		mn, _, ok := c.side(what+" x", ch.X)
		if ok && mn != nil {
			c.need(what+" (nil_sound)", "sgt", mn, constPoly(0))
		} else if ok {
			c.fail("%s: a loaded side for a nil or zero check", what)
		}
		return
	case "inv":
		if ch.X == nil || ch.Y == nil || ch.X.Inv == nil || ch.Y.Inv == nil {
			c.fail("%s: an invariant check needs two invariant sides", what)
			return
		}
		// the stay compare itself, as checkCondition pushes it (its pred is in the cond)
		for _, j := range ch.Conds {
			if j >= 0 && j < len(c.l.Conds) && c.p(c.l.Conds[j].Lhs).equal(c.p(*ch.X.Inv)) && c.p(c.l.Conds[j].Rhs).equal(c.p(*ch.Y.Inv)) {
				c.need(what, c.l.Conds[j].Pred, c.p(*ch.X.Inv), c.p(*ch.Y.Inv))
				return
			}
		}
		c.fail("%s: the compare is not in the guard", what)
		return
	}
	lt := map[string]string{"slt": "slt", "sle": "sle", "ult": "slt", "ule": "sle", "ne": "slt"}[ch.Kind]
	if ch.Kind == "stride" {
		c.stride(what, ch)
		return
	}
	if lt == "" {
		c.fail("%s: unknown kind", what)
		return
	}
	unsigned := ch.Kind == "ult" || ch.Kind == "ule" || ch.Kind == "ne"
	xmn, xmx, okx := c.side(what+" x", ch.X)
	ymn, _, oky := c.side(what+" y", ch.Y)
	if !okx || !oky {
		return
	}
	xl, yl := ch.X.Load != nil, ch.Y.Load != nil
	if xl && yl {
		c.fail("%s: both sides loaded", what)
		return
	}
	if ch.Kind == "ne" && ch.Y.Inv == nil && !yl {
		c.fail("%s: x != y needs y invariant or loaded", what)
	}
	if unsigned {
		if xl {
			c.needLoad(what+" (min x >= 0)", ch, "sge", constPoly(0), *ch.X.Load, false, true)
		} else {
			c.need(what+" (min x >= 0)", "sge", xmn, constPoly(0))
		}
	}
	switch {
	case xl:
		c.needLoad(what+" (Stay.pre)", ch, lt, ymn, *ch.X.Load, true, true)
	case yl:
		c.needLoad(what+" (Stay.pre)", ch, lt, xmx, *ch.Y.Load, false, false)
	default:
		c.need(what+" (Stay.pre)", lt, xmx, ymn)
	}
}

// stride: equal steps (stride_sound, Stay.preD)
func (c *vChecker) stride(what string, ch vCheck) {
	if ch.X == nil || ch.Y == nil || ch.X.Aff == nil || ch.Y.Aff == nil || ch.D == nil {
		c.fail("%s: equal steps need two affine sides and d", what)
		return
	}
	strict, unsigned := false, false
	switch ch.Stay {
	case "slt":
		strict = true
	case "sle":
	case "ult", "ne":
		strict, unsigned = true, true
	case "ule":
		unsigned = true
	default:
		c.fail("%s: unknown stay %q", what, ch.Stay)
		return
	}
	xmn, _, okx := c.side(what+" x", ch.X)
	_, _, oky := c.side(what+" y", ch.Y)
	if !okx || !oky {
		return
	}
	a, b := ch.X.Aff, ch.Y.Aff
	if !c.p(a.Coef).equal(c.p(b.Coef)) || len(a.Terms) > 1 || len(b.Terms) > 1 {
		c.fail("%s: equal steps need the same coef and no inner terms", what)
		return
	}
	d := c.p(*ch.D)
	if !d.equal(c.p(b.Lo).add(c.p(a.Lo), ^uint64(0))) {
		c.fail("%s: d is not y.start - x.start", what)
	}
	if strict {
		c.need(what+" (Stay.preD)", "slt", constPoly(0), d)
	} else {
		c.need(what+" (Stay.preD)", "sle", constPoly(0), d)
	}
	if unsigned {
		c.need(what+" (min x >= 0)", "sge", xmn, constPoly(0))
	}
}

// CheckVersionLoop checks one versioned loop of the report.
// latch: a derived latch count (latch_count in RuleV.lean). The step is a constant in
// [1, 2^30]; btc + 1 is an unsigned division of n - s + step - 1 by step; the guard has
// s < n and n <= 2^63 - 1 - step. That the latch tests the recurrence s + (k+1)*step against
// n is the decomposition (trusted).
func (c *vChecker) latch(d *vLatch) {
	if d.Step < 1 || d.Step > vT30 {
		c.fail("latch count: step %d is not in [1, 2^30]", d.Step)
		return
	}
	if c.l.Btc < 0 {
		c.fail("latch count: derived, but no btc")
		return
	}
	s, n := c.p(d.Start), c.p(d.N)
	num := n.add(s, ^uint64(0)).add(constPoly(d.Step-1), 1)
	q := c.p(c.l.Btc).add(constPoly(1), 1)
	found := false
	for _, e := range c.l.Exprs {
		if e.Op == "other" && e.Kind == "udiv" && len(e.Args) == 2 && c.p(e.ID).equal(q) &&
			c.p(e.Args[0]).equal(num) && c.p(e.Args[1]).equal(constPoly(d.Step)) {
			found = true
			break
		}
	}
	if !found {
		c.fail("latch count: btc is not (n - s + %d) /u %d - 1 (latch_count)", d.Step-1, d.Step)
	}
	c.need("latch count (latch_count)", "slt", s, n)
	c.need("latch count (latch_count)", "sle", n, constPoly(math.MaxInt64-d.Step))
}

func CheckVersionLoop(l *VLoop) []string {
	bad, _ := checkVersionLoop(l)
	return bad
}

func checkVersionLoop(l *VLoop) ([]string, int) {
	c := &vChecker{l: l, polys: map[int]poly{}, used: map[int]bool{}, prune: map[int]int{}}
	if err := c.build(); err != nil {
		c.fail("%v", err)
		return c.bad, 0
	}
	for _, p := range l.Pruned {
		c.prune[p.Cond] = p.By
	}
	c.known = map[int]bool{}
	for _, k := range l.Known {
		c.known[k] = true
	}
	if l.Latch != nil {
		c.latch(l.Latch)
	}
	// Two checks may share a location (a slice expression has two); the panic count below
	// finds a check the report misses.
	for i, ch := range l.Checks {
		c.check(i, ch)
	}
	exits := 0
	for _, ch := range l.Checks {
		if !ch.Growth {
			exits++
		}
	}
	if l.Panics.Original-l.Panics.Fast != exits {
		c.fail("the fast copy drops %d panic exits, the report has %d checks", l.Panics.Original-l.Panics.Fast, exits)
	}
	return c.bad, c.Trusted
}

// CheckVersionReport reads a JSON lines report and checks every loop.
func CheckVersionReport(path string) (loops, checks int, bad []string, err error) {
	loops, checks, _, bad, err = CheckVersionReportT(path)
	return
}

// CheckVersionReportT also counts the guards satisfied by a SCEV proof (trusted).
func CheckVersionReportT(path string) (loops, checks, trusted int, bad []string, err error) {
	fh, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, nil, err
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 1<<20), 1<<28)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var l VLoop
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			return loops, checks, trusted, bad, fmt.Errorf("%s:%d: %v", path, n, err)
		}
		loops++
		checks += len(l.Checks)
		b, tr := checkVersionLoop(&l)
		bad = append(bad, b...)
		trusted += tr
	}
	return loops, checks, trusted, bad, sc.Err()
}
