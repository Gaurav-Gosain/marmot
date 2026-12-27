// tier0decide.go: -tier0decide re-checks the branches that tier0 decides before it emits code
// (backend/tier0/MirBuild.cpp, decideByDominators: MARMOT_TIER0_DOMCHECKS, RANGES and
// RANGELOOP, on by default in dev builds). A decided branch becomes a jump, and the side it
// drops is often a bounds or nil check panic, so a wrong decision is a missing check.
//
// The input is the report MARMOT_TIER0_DECIDE_REPORT=FILE appends: per function the MIR the
// walk decided on (mir::print), the widths of its narrow integer values, and one line per
// decided branch, in the order of the walk. The checker shares no code with the builder. It
// computes its own CFG, reachability and dominators, and justifies each decision from scratch
// on the MIR as earlier decisions left it:
//
//   - a fact from a dominating edge: a block with exactly one incoming edge, from a
//     conditional branch on a compare, knows that compare (or its inverse on the false
//     side). Facts hold in every block the edge's block dominates (go-bce B2, verify/bend).
//   - a signed order whose smaller side is nonnegative is the same unsigned order.
//   - nonnegative values: constants, values narrower than 64 bits, x + 1 with x in
//     [-1, 2^63 - 2] or with x nonnegative and signed less than something, and block parameters in the greatest set whose every incoming value
//     is nonnegative, the parameter itself, or the parameter plus 1 computed where the
//     parameter is signed less than something. Counters in [-1, 2^63 - 2] are found the same
//     way (verify/lean/RangeLoop.lean): every entry is a constant in range (entry_const), a
//     nonnegative value signed less than something on the edge (entry_guarded) or of at most
//     62 bits (entry_narrow), or p + 1 passed on where it is signed less than something (step).
//   - an unsigned compare with a constant that the value's range decides: a narrow value,
//     x & M, x urem C, x >> k.
//
// A decision none of these justifies, or one that picks the other side, is a mismatch.
package main

import (
	"bufio"
	"fmt"
	"math"
	"math/bits"
	"os"
	"strconv"
	"strings"
)

// MIR operations the rules read; every other operation is t0Other.
const (
	t0Other uint8 = iota
	t0Param
	t0Const
	t0Add
	t0Sub
	t0Mul
	t0And
	t0URem
	t0LShr
	t0ICmp
)

// Terminators.
const (
	t0None uint8 = iota
	t0Br
	t0CondBr
	t0Switch
	t0Exit // ret, unreachable
)

// ICmp predicates, in LLVM's numbering.
const (
	pEQ uint8 = iota
	pNE
	pSLT
	pSLE
	pSGT
	pSGE
	pULT
	pULE
	pUGT
	pUGE
)

// t0Func is one function of a report in flat tables indexed by value id and block id.
type t0Func struct {
	name string
	// Values: the defining operation, its width, its predicate (icmp), its operands (-1
	// none), its constant, the block that defines it, and the value's own width (64 unless
	// the report lists it; 0 for a float).
	op    []uint8
	w     []uint8
	aux   []uint8
	a, b  []int32
	imm   []int64
	blk   []int32
	width []uint8
	// Blocks: parameters params[paramOff[i]:paramOff[i+1]], the terminator and its
	// condition, out edges edges[edgeOff[i]:edgeOff[i+1]] (a condbr: true, then false).
	paramOff []int32
	params   []int32
	term     []uint8
	cond     []int32
	edgeOff  []int32
	// Edges: the target and the arguments args[argOff[e]:argOff[e+1]].
	edgeTo []int32
	argOff []int32
	args   []int32
	// The decided branches, in the order of the walk.
	decBlock []int32
	decSide  []bool
}

func (f *t0Func) val(id int) {
	for len(f.op) <= id {
		f.op = append(f.op, t0Other)
		f.w = append(f.w, 64)
		f.aux = append(f.aux, 0)
		f.a = append(f.a, -1)
		f.b = append(f.b, -1)
		f.imm = append(f.imm, 0)
		f.blk = append(f.blk, -1)
		f.width = append(f.width, 64)
	}
}

func (f *t0Func) nblocks() int { return len(f.term) }

// parseT0Report reads every function of a report.
func parseT0Report(path string) ([]*t0Func, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	var out []*t0Func
	var f *t0Func
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	ln := 0
	fail := func(format string, a ...any) error {
		return fmt.Errorf("%s:%d: %s", path, ln, fmt.Sprintf(format, a...))
	}
	for sc.Scan() {
		ln++
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "func @"):
			f = &t0Func{name: line[len("func @"):]}
		case f == nil:
			return nil, fail("line outside a function: %q", line)
		case line == "end":
			f.finish()
			out = append(out, f)
			f = nil
		case strings.HasPrefix(line, "^"):
			b := int32(len(f.term))
			if n, err := strconv.Atoi(line[1:strings.IndexByte(line, '(')]); err != nil || n != int(b) {
				return nil, fail("block %q out of order", line)
			}
			f.term = append(f.term, t0None)
			f.cond = append(f.cond, -1)
			f.paramOff = append(f.paramOff, int32(len(f.params)))
			f.edgeOff = append(f.edgeOff, int32(len(f.edgeTo)))
			for _, p := range valueList(line[strings.IndexByte(line, '(')+1 : strings.IndexByte(line, ')')]) {
				f.val(int(p))
				f.op[p], f.blk[p] = t0Param, b
				f.params = append(f.params, p)
			}
		case strings.HasPrefix(line, "  "):
			if len(f.term) == 0 {
				return nil, fail("instruction before the first block")
			}
			if err := f.inst(strings.TrimSpace(line)); err != nil {
				return nil, fail("%v", err)
			}
		case strings.HasPrefix(line, "width %"):
			var v, w int
			if _, err := fmt.Sscanf(line, "width %%%d %d", &v, &w); err != nil {
				return nil, fail("%v", err)
			}
			f.val(v)
			f.width[v] = uint8(w)
		case strings.HasPrefix(line, "decide ^"):
			var b int
			var side string
			if _, err := fmt.Sscanf(line, "decide ^%d %s", &b, &side); err != nil || (side != "true" && side != "false") {
				return nil, fail("bad decide line %q", line)
			}
			f.decBlock = append(f.decBlock, int32(b))
			f.decSide = append(f.decSide, side == "true")
		default:
			return nil, fail("unknown line %q", line)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if f != nil {
		return nil, fmt.Errorf("%s: function %s has no end line", path, f.name)
	}
	return out, nil
}

// finish closes the last block's parameter and edge ranges and the last edge's arguments.
func (f *t0Func) finish() {
	f.paramOff = append(f.paramOff, int32(len(f.params)))
	f.edgeOff = append(f.edgeOff, int32(len(f.edgeTo)))
	f.argOff = append(f.argOff, int32(len(f.args)))
}

// valueList parses "%1, %2" (or nothing) into value ids.
func valueList(s string) []int32 {
	var out []int32
	for _, t := range strings.Split(s, ",") {
		t = strings.TrimSpace(t)
		if t == "" || t == "_" {
			continue
		}
		n, err := strconv.Atoi(strings.TrimPrefix(t, "%"))
		if err == nil {
			out = append(out, int32(n))
		}
	}
	return out
}

// inst parses one instruction line of the current (last) block.
func (f *t0Func) inst(s string) error {
	b := int32(len(f.term) - 1)
	dst := -1
	if strings.HasPrefix(s, "%") {
		i := strings.Index(s, " = ")
		if i < 0 {
			return fmt.Errorf("bad instruction %q", s)
		}
		n, err := strconv.Atoi(s[1:i])
		if err != nil {
			return err
		}
		dst, s = n, s[i+3:]
	}
	head, rest, _ := strings.Cut(s, " ")
	dot := strings.LastIndexByte(head, '.')
	if dot < 0 {
		return fmt.Errorf("no width in %q", s)
	}
	name := head[:dot]
	w, err := strconv.Atoi(head[dot+1:])
	if err != nil {
		return err
	}
	// The edges, for terminators: "^N(args)" in order.
	edgeAt := strings.IndexByte(rest, '^')
	ops := rest
	if edgeAt >= 0 {
		ops = rest[:edgeAt]
	}
	if name == "call" {
		// The callee, its arguments and results follow; the rules read none of them.
		if i := strings.IndexAny(ops, "@*"); i >= 0 {
			ops = ops[:i]
		}
	}
	var operands []int32
	var imm int64
	var aux int
	for _, t := range strings.Fields(ops) {
		switch {
		case strings.HasPrefix(t, "%"):
			n, err := strconv.Atoi(t[1:])
			if err != nil {
				return fmt.Errorf("operand %q", t)
			}
			operands = append(operands, int32(n))
			f.val(n)
		case strings.HasPrefix(t, "imm="):
			if imm, err = strconv.ParseInt(t[4:], 10, 64); err != nil {
				return err
			}
		case strings.HasPrefix(t, "aux="):
			if aux, err = strconv.Atoi(t[4:]); err != nil {
				return err
			}
		}
	}
	opnd := func(i int) int32 {
		if i < len(operands) {
			return operands[i]
		}
		return -1
	}
	switch name {
	case "br", "condbr", "switch", "ret", "unreachable":
		if f.term[b] != t0None {
			return fmt.Errorf("block %d has two terminators", b)
		}
		f.term[b] = map[string]uint8{"br": t0Br, "condbr": t0CondBr, "switch": t0Switch, "ret": t0Exit, "unreachable": t0Exit}[name]
		if name == "condbr" {
			f.cond[b] = opnd(0)
		}
		for edgeAt >= 0 && edgeAt < len(rest) {
			r := rest[edgeAt+1:]
			open, close := strings.IndexByte(r, '('), strings.IndexByte(r, ')')
			if open < 0 || close < open {
				return fmt.Errorf("bad edge in %q", s)
			}
			to, err := strconv.Atoi(r[:open])
			if err != nil {
				return err
			}
			f.edgeTo = append(f.edgeTo, int32(to))
			f.argOff = append(f.argOff, int32(len(f.args)))
			for _, a := range valueList(r[open+1 : close]) {
				f.val(int(a))
				f.args = append(f.args, a)
			}
			next := strings.IndexByte(r[close:], '^')
			if next < 0 {
				break
			}
			edgeAt += 1 + close + next
		}
		if name == "condbr" && len(f.edgeTo)-int(f.edgeOff[b]) != 2 {
			return fmt.Errorf("condbr without two edges: %q", s)
		}
		return nil
	}
	if dst < 0 {
		return nil
	}
	f.val(dst)
	f.blk[dst], f.w[dst], f.imm[dst], f.aux[dst] = b, uint8(w), imm, uint8(aux)
	f.a[dst], f.b[dst] = opnd(0), opnd(1)
	f.op[dst] = map[string]uint8{"const": t0Const, "add": t0Add, "sub": t0Sub, "mul": t0Mul, "and": t0And, "urem": t0URem, "lshr": t0LShr, "icmp": t0ICmp}[name]
	return nil
}

// t0Key is a fact: the compare (pred, w, a, b) is true. An operand is a value id or, with
// ka or kb set, a constant's bits.
type t0Key struct {
	pred, w uint8
	ka, kb  bool
	a, b    uint64
}

func invPred(p uint8) uint8 {
	return [...]uint8{pNE, pEQ, pSGE, pSGT, pSLE, pSLT, pUGE, pUGT, pULE, pULT}[p]
}

func swapPred(p uint8) uint8 {
	return [...]uint8{pEQ, pNE, pSGT, pSGE, pSLT, pSLE, pUGT, pUGE, pULT, pULE}[p]
}

func mask(w uint8) uint64 {
	if w >= 64 {
		return math.MaxUint64
	}
	return 1<<w - 1
}

// t0Check holds the state of one function's check: the CFG, the dominators, the branches
// decided so far, and the nonnegative sets.
type t0Check struct {
	f        *t0Func
	reach    []bool
	order    []int32 // reverse postorder index, -1 unreachable
	rpo      []int32
	idom     []int32   // as blocks; the entry's is itself
	edgeFrom []int32   // per edge: the block whose terminator it is
	inEdges  [][]int32 // per block: the edges into it from reachable blocks
	kept     []int8    // per block: -1 undecided, 1 true edge kept, 0 false edge kept
	alive    []bool    // per block: reached from the entry over the edges still taken
	setsOK   bool
	nonneg   []bool // per value: a block parameter known nonnegative
	atLeastM []bool // per value: a block parameter known in [-1, 2^63 - 2]
}

func newT0Check(f *t0Func) *t0Check {
	n := f.nblocks()
	c := &t0Check{f: f, reach: make([]bool, n), order: make([]int32, n), idom: make([]int32, n), kept: make([]int8, n),
		edgeFrom: make([]int32, len(f.edgeTo)), inEdges: make([][]int32, n)}
	for i := range c.kept {
		c.kept[i], c.order[i], c.idom[i] = -1, -1, -1
	}
	if n == 0 {
		return c
	}
	// Reverse postorder over the terminators' edges.
	type frame struct{ b, i int32 }
	stack := []frame{{0, 0}}
	c.reach[0] = true
	var post []int32
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		lo, hi := f.edgeOff[top.b], f.edgeOff[top.b+1]
		if lo+top.i < hi {
			s := f.edgeTo[lo+top.i]
			top.i++
			if !c.reach[s] {
				c.reach[s] = true
				stack = append(stack, frame{s, 0})
			}
			continue
		}
		post = append(post, top.b)
		stack = stack[:len(stack)-1]
	}
	for i := len(post) - 1; i >= 0; i-- {
		c.order[post[i]] = int32(len(c.rpo))
		c.rpo = append(c.rpo, post[i])
	}
	// Predecessors among reachable blocks, and the edges into each block.
	preds := make([][]int32, n)
	for b := 0; b < n; b++ {
		for e := f.edgeOff[b]; e < f.edgeOff[b+1]; e++ {
			c.edgeFrom[e] = int32(b)
			if c.reach[b] {
				preds[f.edgeTo[e]] = append(preds[f.edgeTo[e]], int32(b))
				c.inEdges[f.edgeTo[e]] = append(c.inEdges[f.edgeTo[e]], e)
			}
		}
	}
	c.markAlive()
	// Immediate dominators (Cooper, Harvey and Kennedy) over the reverse postorder.
	c.idom[0] = 0
	for changed := true; changed; {
		changed = false
		for _, b := range c.rpo[1:] {
			nd := int32(-1)
			for _, p := range preds[b] {
				if c.idom[p] < 0 {
					continue
				}
				if nd < 0 {
					nd = p
					continue
				}
				x, y := p, nd
				for x != y {
					for c.order[x] > c.order[y] {
						x = c.idom[x]
					}
					for c.order[y] > c.order[x] {
						y = c.idom[y]
					}
				}
				nd = x
			}
			if nd != c.idom[b] {
				c.idom[b] = nd
				changed = true
			}
		}
	}
	return c
}

// live: edge e is still taken: its block is alive, and a decided branch drops one of its
// two edges.
func (c *t0Check) live(e int32) bool {
	b := c.edgeFrom[e]
	if !c.alive[b] {
		return false
	}
	if c.f.term[b] != t0CondBr || c.kept[b] < 0 {
		return true
	}
	lo := c.f.edgeOff[b]
	return (c.kept[b] == 1 && e == lo) || (c.kept[b] == 0 && e == lo+1)
}

// markAlive recomputes the blocks reached from the entry over the edges still taken.
func (c *t0Check) markAlive() {
	f := c.f
	c.alive = make([]bool, f.nblocks())
	c.alive[0] = true
	work := []int32{0}
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		for e := f.edgeOff[b]; e < f.edgeOff[b+1]; e++ {
			if s := f.edgeTo[e]; c.live(e) && !c.alive[s] {
				c.alive[s] = true
				work = append(work, s)
			}
		}
	}
}

// isConst reports a constant's bits.
func (c *t0Check) isConst(v int32) (uint64, bool) {
	if v < 0 || int(v) >= len(c.f.op) || c.f.op[v] != t0Const {
		return 0, false
	}
	return uint64(c.f.imm[v]) & mask(c.f.w[v]), true
}

func (c *t0Check) opndKey(v int32) (bool, uint64) {
	if k, ok := c.isConst(v); ok {
		return true, k
	}
	return false, uint64(v)
}

// edgeFact is the fact on the only edge into block x, if x has one incoming edge and it
// comes from a conditional branch (on a compare) with two different targets.
func (c *t0Check) edgeFact(x int32) (t0Key, bool) {
	f := c.f
	src, edge, n := int32(-1), int32(-1), 0
	for _, e := range c.inEdges[x] {
		if c.live(e) {
			src, edge = c.edgeFrom[e], e
			n++
		}
	}
	if n != 1 || f.term[src] != t0CondBr || c.kept[src] >= 0 {
		return t0Key{}, false
	}
	cv := f.cond[src]
	if cv < 0 || int(cv) >= len(f.op) || f.op[cv] != t0ICmp {
		return t0Key{}, false
	}
	t, fl := f.edgeOff[src], f.edgeOff[src]+1
	if f.edgeTo[t] == f.edgeTo[fl] {
		return t0Key{}, false
	}
	p := f.aux[cv]
	if p > pUGE {
		return t0Key{}, false
	}
	if edge == fl {
		p = invPred(p)
	}
	k := t0Key{pred: p, w: f.w[cv]}
	k.ka, k.a = c.opndKey(f.a[cv])
	k.kb, k.b = c.opndKey(f.b[cv])
	return k, true
}

// domFacts are the edge facts of b and of every block that dominates it.
func (c *t0Check) domFacts(b int32) []t0Key {
	var out []t0Key
	for x := b; ; x = c.idom[x] {
		if k, ok := c.edgeFact(x); ok {
			out = append(out, k)
		}
		if x == 0 || c.idom[x] < 0 {
			return out
		}
	}
}

// guardedBelow: a fact v <s X (64 bits) holds on entry to block b.
func (c *t0Check) guardedBelow(v int32, b int32) bool {
	for _, k := range c.domFacts(b) {
		if k.w == 64 && ((k.pred == pSLT && !k.ka && k.a == uint64(v)) || (k.pred == pSGT && !k.kb && k.b == uint64(v))) {
			return true
		}
	}
	return false
}

// isNonneg: v is at least 0 as a signed 64-bit integer, given the parameter sets.
func (c *t0Check) isNonneg(v int32) bool {
	f := c.f
	if k, ok := c.isConst(v); ok {
		return f.w[v] < 64 || int64(k) >= 0
	}
	if v < 0 || int(v) >= len(f.op) {
		return false
	}
	if f.width[v] == 0 {
		return false
	}
	if f.width[v] < 64 {
		return true
	}
	switch f.op[v] {
	case t0Add:
		// x + 1 with x in [-1, 2^63 - 2] (body_nonneg), or with x nonnegative and signed
		// less than something where the add is (add_guarded).
		one, ok := c.isConst(f.b[v])
		if f.w[v] != 64 || !ok || one != 1 {
			return false
		}
		return c.inRange(f.a[v]) || c.isNonneg(f.a[v]) && c.guardedBelow(f.a[v], f.blk[v])
	case t0Param:
		return c.nonneg[v]
	}
	return false
}

// inRange: v is in [-1, 2^63 - 2] as a signed 64-bit integer, given the parameter sets.
func (c *t0Check) inRange(v int32) bool {
	if k, ok := c.isConst(v); ok {
		return c.f.w[v] == 64 && int64(k) >= -1 && int64(k) < math.MaxInt64
	}
	return v >= 0 && int(v) < len(c.f.op) && c.f.op[v] == t0Param && c.atLeastM[v]
}

// incoming calls fn for every value passed now to parameter p, with the block that passes it.
func (c *t0Check) incoming(p int32, fn func(a, src int32) bool) bool {
	f := c.f
	h := f.blk[p]
	idx := int32(-1)
	for i := f.paramOff[h]; i < f.paramOff[h+1]; i++ {
		if f.params[i] == p {
			idx = i - f.paramOff[h]
		}
	}
	if h == 0 || idx < 0 || !c.reach[h] {
		return false
	}
	for _, e := range c.inEdges[h] {
		if !c.live(e) {
			continue
		}
		b := c.edgeFrom[e]
		if f.term[b] != t0Br && f.term[b] != t0CondBr && f.term[b] != t0Switch {
			return false
		}
		if f.argOff[e]+idx >= f.argOff[e+1] {
			return false
		}
		if !fn(f.args[f.argOff[e]+idx], b) {
			return false
		}
	}
	return true
}

// sets computes the greatest sets of block parameters that are nonnegative and in
// [-1, 2^63 - 2] on every execution: each parameter of a set receives only values that are
// such, given the sets (an inductive invariant over the steps of an execution).
func (c *t0Check) sets() {
	if c.setsOK {
		return
	}
	f := c.f
	c.nonneg = make([]bool, len(f.op))
	c.atLeastM = make([]bool, len(f.op))
	for _, p := range f.params {
		c.nonneg[p] = f.width[p] == 64
		c.atLeastM[p] = f.width[p] == 64
	}
	plus1 := func(a, p int32) bool {
		one, ok := c.isConst(f.b[a])
		return f.op[a] == t0Add && f.w[a] == 64 && f.a[a] == p && ok && one == 1
	}
	for changed := true; changed; {
		changed = false
		for _, p := range f.params {
			if c.nonneg[p] && !c.incoming(p, func(a, src int32) bool {
				if a == p {
					return true
				}
				if int(a) < len(f.op) && plus1(a, p) {
					return c.guardedBelow(p, f.blk[a])
				}
				return c.isNonneg(a)
			}) {
				c.nonneg[p], changed = false, true
			}
			if c.atLeastM[p] && !c.incoming(p, func(a, src int32) bool {
				if a == p {
					return true
				}
				if _, ok := c.isConst(a); ok {
					return c.inRange(a)
				}
				if int(a) < len(f.op) && plus1(a, p) {
					return c.guardedBelow(a, src)
				}
				// 62 bits at most: 63 reach 2^63 - 1 (RangeLoop.lean entry_narrow, narrow63_wrong).
				return c.isNonneg(a) && (f.width[a] != 0 && f.width[a] < 63 || c.guardedBelow(a, src))
			}) {
				c.atLeastM[p], changed = false, true
			}
		}
	}
	c.setsOK = true
}

// maxOf is the largest unsigned value v can have at width w.
func (c *t0Check) maxOf(v int32, w uint8) uint64 {
	f := c.f
	all := mask(w)
	if k, ok := c.isConst(v); ok {
		return k & all
	}
	m := all
	if f.width[v] != 0 && f.width[v] < w {
		m = mask(f.width[v])
	}
	if f.w[v] != w {
		return m
	}
	switch f.op[v] {
	case t0And:
		if k, ok := c.isConst(f.b[v]); ok {
			return min(m, k&all)
		}
		if k, ok := c.isConst(f.a[v]); ok {
			return min(m, k&all)
		}
	case t0URem:
		if k, ok := c.isConst(f.b[v]); ok && k != 0 {
			return min(m, k-1)
		}
	case t0LShr:
		if k, ok := c.isConst(f.b[v]); ok && w == 64 && k > 0 && k < 64 {
			return min(m, 1<<(64-k)-1)
		}
	}
	return m
}

// byRange decides an unsigned compare of a value with a constant from the value's range:
// 1 true, 0 false, -1 not decided.
func (c *t0Check) byRange(p uint8, cv int32) int {
	f := c.f
	ka, aConst := c.isConst(f.a[cv])
	kb, bConst := c.isConst(f.b[cv])
	var x int32
	var k uint64
	switch {
	case bConst && !aConst:
		x, k = f.a[cv], kb
	case aConst && !bConst:
		x, k, p = f.b[cv], ka, swapPred(p)
	default:
		return -1
	}
	if x < 0 || int(x) >= len(f.op) {
		return -1
	}
	m := c.maxOf(x, f.w[cv])
	switch {
	case p == pULT && m < k, p == pULE && m <= k:
		return 1
	case p == pUGE && m < k, p == pUGT && m <= k:
		return 0
	}
	return -1
}

// loopBounds proves index < length. Follow the parameter dependencies
// to all initial constants. A guarded unit increment cannot lower the
// minimum. Use dominating tests for the upper bounds at this particular
// comparison, and reject any intermediate result outside [0, MaxInt64].
func (c *t0Check) loopBounds(block, cv int32) bool {
	f := c.f
	if f.w[cv] != 64 || f.aux[cv] != pUGE {
		return false
	}
	facts := c.domFacts(block)
	type interval struct{ lo, hi uint64 }
	budget := 128
	var bounds func(int32) (interval, bool)
	bounds = func(v int32) (interval, bool) {
		budget--
		if budget < 0 || v < 0 || f.width[v] != 64 || f.w[v] != 64 {
			return interval{}, false
		}
		switch f.op[v] {
		case t0Const:
			k := uint64(f.imm[v])
			return interval{k, k}, f.imm[v] >= 0
		case t0Param:
			r := interval{math.MaxUint64, math.MaxInt64}
			seen := map[int32]bool{}
			var visit func(int32) bool
			visit = func(p int32) bool {
				if seen[p] {
					return true
				}
				seen[p] = true
				return c.incoming(p, func(a, _ int32) bool {
					budget--
					if budget < 0 {
						return false
					}
					if k, ok := c.isConst(a); ok {
						r.lo = min(r.lo, k)
						return k <= math.MaxInt64
					}
					if f.op[a] == t0Param && f.blk[a] == f.blk[v] {
						return visit(a)
					}
					step, ok := c.isConst(f.b[a])
					return f.op[a] == t0Add && f.w[a] == 64 && f.a[a] == p &&
						ok && step == 1 && c.guardedBelow(p, f.blk[a])
				})
			}
			if !visit(v) {
				return interval{}, false
			}
			for _, k := range facts {
				if k.w == 64 && k.pred == pSLT && !k.ka && k.a == uint64(v) &&
					k.kb && k.b > 0 && k.b <= math.MaxInt64 {
					r.hi = min(r.hi, k.b-1)
				}
			}
			return r, r.lo <= r.hi
		case t0Add, t0Sub, t0Mul:
			x, ok := bounds(f.a[v])
			if !ok {
				return interval{}, false
			}
			y, ok := bounds(f.b[v])
			if !ok {
				return interval{}, false
			}
			switch f.op[v] {
			case t0Sub:
				return interval{x.lo - y.hi, x.hi - y.lo}, x.lo >= y.hi
			case t0Add:
				return interval{x.lo + y.lo, x.hi + y.hi}, x.hi+y.hi <= math.MaxInt64
			default:
				top, hi := bits.Mul64(x.hi, y.hi)
				return interval{x.lo * y.lo, hi}, top == 0 && hi <= math.MaxInt64
			}
		}
		return interval{}, false
	}
	limit, ok := bounds(f.b[cv])
	if !ok {
		return false
	}
	index, ok := bounds(f.a[cv])
	return ok && index.hi < limit.lo
}

// decide justifies the branch of block b: 1 true, 0 false, -1 no rule decides it.
func (c *t0Check) decide(b int32) (int, string) {
	f := c.f
	if !c.reach[b] || f.term[b] != t0CondBr || c.kept[b] >= 0 {
		return -1, "not an undecided conditional branch of a reachable block"
	}
	cv := f.cond[b]
	if cv < 0 || int(cv) >= len(f.op) || f.op[cv] != t0ICmp || f.aux[cv] > pUGE {
		return -1, "the condition is not a compare"
	}
	facts := map[t0Key]bool{}
	for _, k := range c.domFacts(b) {
		facts[k] = true
		if k.w != 64 {
			continue
		}
		var u uint8
		var small int32
		var smallK, smallConst = uint64(0), false
		switch k.pred {
		case pSLT, pSLE:
			u = map[uint8]uint8{pSLT: pULT, pSLE: pULE}[k.pred]
			smallConst, smallK, small = k.ka, k.a, int32(k.a)
		case pSGT, pSGE:
			u = map[uint8]uint8{pSGT: pUGT, pSGE: pUGE}[k.pred]
			smallConst, smallK, small = k.kb, k.b, int32(k.b)
		default:
			continue
		}
		ok := false
		if smallConst {
			ok = int64(smallK) >= 0
		} else {
			c.sets()
			ok = c.isNonneg(small)
		}
		if ok {
			q := k
			q.pred = u
			facts[q] = true
		}
	}
	p := f.aux[cv]
	key := func(p uint8, swapped bool) t0Key {
		k := t0Key{pred: p, w: f.w[cv]}
		x, y := f.a[cv], f.b[cv]
		if swapped {
			k.pred, x, y = swapPred(p), y, x
		}
		k.ka, k.a = c.opndKey(x)
		k.kb, k.b = c.opndKey(y)
		return k
	}
	switch {
	case facts[key(p, false)] || facts[key(p, true)]:
		return 1, "dominating fact"
	case facts[key(invPred(p), false)] || facts[key(invPred(p), true)]:
		return 0, "dominating fact"
	}
	if r := c.byRange(p, cv); r >= 0 {
		return r, "value range"
	}
	if c.loopBounds(b, cv) {
		return 0, "bounded index"
	}
	return -1, "no fact or range decides it"
}

// checkT0 checks every decision of f in order; each checked decision is applied before the
// next, as the builder applied it. It returns one line per mismatch.
func checkT0(f *t0Func) (bad []string) {
	c := newT0Check(f)
	for i, b := range f.decBlock {
		if b < 0 || int(b) >= f.nblocks() {
			bad = append(bad, fmt.Sprintf("%s: decided ^%d: no such block", f.name, b))
			continue
		}
		got, why := c.decide(b)
		want := 0
		if f.decSide[i] {
			want = 1
		}
		if got != want {
			bad = append(bad, fmt.Sprintf("%s: ^%d decided %v: %s", f.name, b, f.decSide[i], why))
		}
		if f.term[b] == t0CondBr && c.kept[b] < 0 {
			c.kept[b] = int8(want)
			c.setsOK = false
			c.markAlive()
		}
	}
	return bad
}

// CheckTier0Decide checks every function of a report. It returns the number of functions
// and decisions and the mismatches.
func CheckTier0Decide(path string) (funcs, decisions int, bad []string, err error) {
	fs, err := parseT0Report(path)
	if err != nil {
		return 0, 0, nil, err
	}
	for _, f := range fs {
		decisions += len(f.decBlock)
		bad = append(bad, checkT0(f)...)
	}
	return len(fs), decisions, bad, nil
}
