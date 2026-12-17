package main

// cards.go: the card rule of MARMOT_WB=cards on the emitted MLIR (llvm dialect). With cards, the
// concurrent collector rescans at its second stop the objects on the cards that stores dirtied
// (runtime/core/src/gc.c scan_dirty_cards): a small object whole, a large object only on its
// dirty cards. A pointer that the program writes into the heap while the mark runs and that the
// mark does not see is lost unless the card of the word it was written to is dirty at the second
// stop. Cards are cleared at the first stop, and the world stops only at calls (async stops by
// signal are retried, gc.c rt_wbmove). So the rule: every store of a pointer word and every copy
// into memory that may be the heap has a mark of the card of each pointer word it writes, between
// the last call before it and the first call after it, on every path.
//
// Marks: the inline card mark (load of the card, test, store of 0), @marmot.card, and
// rt_card_range(dst, n). rt_wbmove is a copy that marks its own cards. A mark covers the word
// at the same address (the same base value and constant offset), a range covers its bytes, and
// any mark into a heap allocation of at most 32 KiB covers every word of that allocation (the
// collector rescans such an object whole).
//
// Stores that need no card: into an alloca or a global (roots, rescanned at the second stop), and
// of values that point at no object or at an object the collector has marked: constants, nil,
// addresses of globals and functions, and pointers from an allocation call (allocated during the
// mark, an object is marked; allocated before it, it was a root at the first stop while the
// function held it).

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

type cardsResult struct {
	funcs, stores, copies, covered int
	exempt                         map[string]int
	bad                            []string
}

// allocFuncs return a new heap object (field 0 of the result for slices).
var allocFuncs = map[string]bool{
	"@runtime.newobject": true, "@runtime.mallocgc": true, "@runtime.makeslice": true,
	"@runtime.makeslice64": true, "@runtime.growslice": true, "@runtime.newarray": true,
	// the rest of codegen allocResult
	"@runtime.makemap": true, "@runtime.makemap_small": true, "@runtime.makechan": true,
	"@runtime.convT16": true, "@runtime.convT32": true, "@runtime.convT64": true, "@runtime.convTstring": true,
	"@runtime.convTslice": true, "@runtime.concatstring2": true, "@runtime.concatstring3": true,
	"@runtime.concatstring4": true, "@runtime.concatstring5": true, "@runtime.concatstrings": true,
	"@runtime.slicebytetostring": true, "@runtime.slicerunetostring": true, "@runtime.intstring": true,
	"@runtime.stringtoslicebyte": true, "@runtime.stringtoslicerune": true,
}

// noStop: calls that cannot stop the world: the card and barrier helpers.
var noStop = map[string]bool{
	"@rt_card_range": true, "@marmot.card": true, "@rt_wb": true, "@rt_wb_range": true, "@rt_wbmove": true,
}

const smallObjectBytes = 32 << 10

type cardsFn struct {
	f      *Func
	descs  map[string]*tdesc
	consts map[string]bool // constant globals of the module
	norms  map[string]norm
	class  map[string]string // memo: "stack", "global", "alloc:%v", "" (unknown)
}

type norm struct {
	base string
	off  int64
}

var (
	reCopyType    = regexp.MustCompile(`\{go\.copytype = "(?:type:)?(.*?)"\}`)
	reConstGlobal = regexp.MustCompile(`^\s*llvm\.mlir\.global\s+(?:\w+\s+)*constant\s+@("(?:[^"\\]|\\.)*"|[\w.$]+)`)
)

// readConstGlobals: the globals a module defines as constant.
func readConstGlobals(path string) (map[string]bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for l := range strings.SplitSeq(string(b), "\n") {
		if m := reConstGlobal.FindStringSubmatch(l); m != nil {
			out[symName(m[1])] = true
		}
	}
	return out, nil
}

// checkCards checks each file, with the type descriptors of all of them (the modules of one
// program: a copy may name the descriptor of a type of another package).
func checkCards(paths []string) (map[string]*cardsResult, error) {
	descs := map[string]*tdesc{}
	for _, p := range paths {
		d, err := readDescs(p)
		if err != nil {
			return nil, err
		}
		for k, v := range d {
			descs[k] = v
		}
	}
	out := map[string]*cardsResult{}
	for _, path := range paths {
		consts, err := readConstGlobals(path)
		if err != nil {
			return nil, err
		}
		fh, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		fns, err := Parse(fh)
		fh.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %v", path, err)
		}
		res := &cardsResult{exempt: map[string]int{}}
		for _, f := range fns {
			res.funcs++
			c := &cardsFn{f: f, descs: descs, consts: consts, norms: map[string]norm{}, class: map[string]string{}}
			c.check(res)
			if a, ok := cardsAllow[f.Name]; ok && a.needs != "" && !reaches(f, a.needs) {
				res.bad = append(res.bad, fmt.Sprintf("%s: is on the allow list because it copies pointers with %s, but no call to it is reachable", f.Name, a.needs))
			}
		}
		out[path] = res
	}
	return out, nil
}

func gepText(op *Op) []string {
	if op == nil || op.Name != "llvm.getelementptr" {
		return nil
	}
	return reGEP.FindStringSubmatch("llvm.getelementptr" + op.Text)
}

// normOf: v as base + constant byte offset, through getelementptr with constant indices.
func (c *cardsFn) normOf(v string) norm {
	if n, ok := c.norms[v]; ok {
		return n
	}
	n := norm{base: v}
	if g := gepText(c.f.Def[v]); g != nil {
		consts := map[string]int64{}
		for _, o := range c.f.Def[v].Operands[1:] {
			if k, _, ok := c.f.Const(o); ok {
				consts[o] = k
			}
		}
		if off, stride, _, ok := gepOffset(g[2], g[3], consts); ok && stride == 0 {
			b := c.normOf(g[1])
			n = norm{base: b.base, off: b.off + off}
		}
	}
	c.norms[v] = n
	return n
}

// classOf: where pointer v points: "stack", "global", "alloc:SITE" (a heap allocation by this
// function), or "" (unknown: maybe the heap).
func (c *cardsFn) classOf(v string) string {
	if k, ok := c.class[v]; ok {
		return k
	}
	c.class[v] = "" // cycles through block arguments: unknown until proved
	k := c.classOf1(v)
	c.class[v] = k
	return k
}

func (c *cardsFn) classOf1(v string) string {
	op := c.f.Def[v]
	if op == nil {
		b := c.f.ArgOf[v]
		if b == nil || len(b.Preds) == 0 {
			return "" // function argument
		}
		i := c.f.ArgIdx[v]
		k0 := "?"
		for _, p := range b.Preds {
			for _, s := range p.Succs {
				if s.Block != b.Name || i >= len(s.Operands) {
					continue
				}
				k := c.classOf(s.Operands[i])
				if k0 == "?" {
					k0 = k
				} else if k != k0 {
					return ""
				}
			}
		}
		if k0 == "?" {
			return ""
		}
		return k0
	}
	switch op.Name {
	case "llvm.alloca":
		return "stack"
	case "llvm.mlir.addressof":
		return "global"
	case "llvm.getelementptr":
		if g := gepText(op); g != nil {
			return c.classOf(g[1])
		}
	case "llvm.select":
		if len(op.Operands) == 3 {
			a, b := c.classOf(op.Operands[1]), c.classOf(op.Operands[2])
			if a == b {
				return a
			}
		}
	case "llvm.extractvalue":
		// field 0 of a slice from an allocation call
		if len(op.Operands) == 1 && strings.Contains(op.Text, "[0]") {
			if d := c.f.Def[op.Operands[0]]; d != nil && d.Name == "llvm.call" && allocFuncs[callee(d)] {
				return "alloc:" + op.Operands[0]
			}
		}
	case "llvm.load":
		// a stack slot whose every store holds pointers of one class (the open-coded defer
		// keeps getg() in one)
		if len(op.Operands) == 1 {
			return c.slotClass(op.Operands[0])
		}
	case "llvm.call":
		if allocFuncs[callee(op)] {
			return "alloc:" + v
		}
		if callee(op) == "@runtime.getg" {
			// the running goroutine's g: its rt_g slot is a root, scanned again at the second stop
			return "g"
		}
	}
	return ""
}

// slotClass: the class of the pointers stored in alloca slot s, when s is used only as the
// address of whole loads and stores and every store puts a pointer of that one class; else "".
func (c *cardsFn) slotClass(s string) string {
	if d := c.f.Def[s]; d == nil || d.Name != "llvm.alloca" {
		return ""
	}
	k0 := "?"
	for _, b := range c.f.Blocks {
		for _, op := range b.Ops {
			uses := false
			for i, o := range op.Operands {
				if o != s {
					continue
				}
				uses = true
				switch {
				case op.Name == "llvm.load" && i == 0:
				case op.Name == "llvm.store" && i == 1 && len(op.Operands) == 2 && op.Operands[0] != s:
					k := c.classOf(op.Operands[0])
					if k0 == "?" {
						k0 = k
					} else if k != k0 {
						return ""
					}
				default:
					return "" // the slot's address goes elsewhere
				}
			}
			for _, o := range op.RegionValues {
				if o == s && !uses {
					return ""
				}
			}
			for _, sc := range b.Succs {
				for _, o := range sc.Operands {
					if o == s {
						return ""
					}
				}
			}
		}
	}
	if k0 == "?" {
		return ""
	}
	return k0
}

// allocSmall: the allocation site value s is runtime.newobject of a type of at most 32 KiB.
func (c *cardsFn) allocSmall(site string) bool {
	op := c.f.Def[site]
	if op == nil || callee(op) != "@runtime.newobject" || len(op.Operands) < 1 {
		return false
	}
	t := c.f.Def[op.Operands[0]]
	if t == nil || t.Name != "llvm.mlir.addressof" {
		return false
	}
	m := reAddrOf.FindStringSubmatch("llvm.mlir.addressof" + t.Text)
	if m == nil {
		return false
	}
	d := c.descs[m[1]]
	return d != nil && d.size > 0 && d.size <= smallObjectBytes
}

// noObject: value v (a pointer) points at no object the mark could miss.
func (c *cardsFn) noObject(v string) (string, bool) {
	op := c.f.Def[v]
	if op == nil {
		return "", false
	}
	switch op.Name {
	case "llvm.mlir.zero", "llvm.mlir.undef", "llvm.mlir.constant", "llvm.mlir.poison":
		return "constant", true
	case "llvm.mlir.addressof":
		return "global", true
	}
	switch k := c.classOf(v); {
	case strings.HasPrefix(k, "alloc:"):
		return "allocation", true
	case k == "stack":
		// stacks are roots, scanned again at the second stop
		return "stack address", true
	}
	return "", false
}

// leafExempt: every pointer leaf of aggregate value v at the given offsets is exempt. Values
// built by insertvalue from undef or zero are followed; anything else is not.
func (c *cardsFn) leavesExempt(v string, t *ttype) (string, bool) {
	if len(t.fields) == 0 && t.elem == nil {
		return c.noObject(v)
	}
	op := c.f.Def[v]
	if op == nil {
		return "", false
	}
	switch op.Name {
	case "llvm.mlir.zero", "llvm.mlir.undef", "llvm.mlir.poison":
		return "constant", true
	case "llvm.insertvalue":
		// %r = llvm.insertvalue %x, %agg[i, ...] : T
		if len(op.Operands) != 2 {
			return "", false
		}
		why := ""
		// the inserted value: its own type is not printed, so it is checked as a pointer only
		// when it is a known no-object value
		if r, ok := c.noObject(op.Operands[0]); ok {
			why = r
		} else if d := c.f.Def[op.Operands[0]]; d != nil && !strings.Contains(op.Text, "ptr") {
			why = "constant"
		} else {
			return "", false
		}
		r2, ok := c.leavesExempt(op.Operands[1], t)
		if !ok {
			return "", false
		}
		if r2 != "constant" {
			why = r2
		}
		return why, true
	}
	return "", false
}

type cardSet struct {
	top   bool
	words map[norm]bool
	rng   map[norm]int64 // range marks: base+off, length
	objs  map[string]bool
}

func newTop() *cardSet { return &cardSet{top: true} }
func newEmpty() *cardSet {
	return &cardSet{words: map[norm]bool{}, rng: map[norm]int64{}, objs: map[string]bool{}}
}

func (s *cardSet) clone() *cardSet {
	if s.top {
		return newTop()
	}
	n := newEmpty()
	for k := range s.words {
		n.words[k] = true
	}
	for k, v := range s.rng {
		n.rng[k] = v
	}
	for k := range s.objs {
		n.objs[k] = true
	}
	return n
}

func (s *cardSet) meet(o *cardSet) *cardSet {
	if s.top {
		return o.clone()
	}
	if o.top {
		return s.clone()
	}
	n := newEmpty()
	for k := range s.words {
		if o.words[k] {
			n.words[k] = true
		}
	}
	for k, v := range s.rng {
		if w, ok := o.rng[k]; ok {
			n.rng[k] = min(v, w)
		}
	}
	for k := range s.objs {
		if o.objs[k] {
			n.objs[k] = true
		}
	}
	return n
}

func (s *cardSet) equal(o *cardSet) bool {
	if s.top || o.top {
		return s.top == o.top
	}
	if len(s.words) != len(o.words) || len(s.rng) != len(o.rng) || len(s.objs) != len(o.objs) {
		return false
	}
	for k := range s.words {
		if !o.words[k] {
			return false
		}
	}
	for k, v := range s.rng {
		if o.rng[k] != v {
			return false
		}
	}
	for k := range s.objs {
		if !o.objs[k] {
			return false
		}
	}
	return true
}

func (s *cardSet) covers(w norm, obj string) bool {
	if s.top || s.words[w] || obj != "" && s.objs[obj] {
		return true
	}
	for k, n := range s.rng {
		if k.base == w.base && w.off >= k.off && w.off < k.off+n {
			return true
		}
	}
	return false
}

// event kinds in a block, in op order
type cardEv struct {
	op    *Op
	stop  bool
	mark  *norm
	rlen  int64 // > 0: a range mark of rlen bytes at mark
	obj   string
	words []norm // a store or copy: the pointer words it writes
	wobj  string // the small allocation the words are in, or ""
	what  string
}

func (c *cardsFn) cardMarkOf(op *Op) (string, bool) {
	// %c = llvm.load %g : !llvm.ptr -> i8, %g = getelementptr %base[%i] i8, %base = load @rt_card_table,
	// %i = and(lshr(ptrtoint X, 9), mask)
	if op.Name != "llvm.load" || len(op.Operands) != 1 || !strings.HasSuffix(strings.TrimSpace(op.Text), "-> i8") {
		return "", false
	}
	g := gepText(c.f.Def[op.Operands[0]])
	if g == nil || len(c.f.Def[op.Operands[0]].Operands) != 2 {
		return "", false
	}
	bl := c.f.Def[g[1]]
	if bl == nil || bl.Name != "llvm.load" || len(bl.Operands) != 1 {
		return "", false
	}
	if a := c.f.Def[bl.Operands[0]]; a == nil || a.Name != "llvm.mlir.addressof" || !strings.Contains(a.Text, "@rt_card_table") {
		return "", false
	}
	and := c.f.Def[c.f.Def[op.Operands[0]].Operands[1]]
	if and == nil || and.Name != "llvm.and" || len(and.Operands) != 2 {
		return "", false
	}
	if k, _, ok := c.f.Const(and.Operands[1]); !ok || k != 1<<27-1 {
		return "", false
	}
	sh := c.f.Def[and.Operands[0]]
	if sh == nil || sh.Name != "llvm.lshr" || len(sh.Operands) != 2 {
		return "", false
	}
	if k, _, ok := c.f.Const(sh.Operands[1]); !ok || k != 9 {
		return "", false
	}
	pi := c.f.Def[sh.Operands[0]]
	if pi == nil || pi.Name != "llvm.ptrtoint" || len(pi.Operands) != 1 {
		return "", false
	}
	// the test: cond_br (load != 0) whose true successor stores 0 to the card
	if !c.marksWhenClean(op) {
		return "", false
	}
	return pi.Operands[0], true
}

// marksWhenClean: the card load op is tested against 0 and the true successor stores 0 to the
// same card address and goes on to the false successor.
func (c *cardsFn) marksWhenClean(ld *Op) bool {
	b := ld.Block
	t := b.Ops[len(b.Ops)-1]
	if t.Name != "llvm.cond_br" || len(t.Operands) < 1 || len(b.Succs) != 2 {
		return false
	}
	ic := c.f.Def[t.Operands[0]]
	if ic == nil || ic.Name != "llvm.icmp" || !strings.Contains(ic.Text, "\"ne\"") || len(ic.Operands) != 2 || ic.Operands[0] != ld.Results[0] {
		return false
	}
	if k, _, ok := c.f.Const(ic.Operands[1]); !ok || k != 0 {
		return false
	}
	mb := c.f.ByName[b.Succs[0].Block]
	if mb == nil || len(mb.Succs) != 1 || mb.Succs[0].Block != b.Succs[1].Block {
		return false
	}
	var ops []*Op // the mark block: constants, one store of 0 to the card, a branch
	for _, o := range mb.Ops {
		if o.Name != "llvm.mlir.constant" {
			ops = append(ops, o)
		}
	}
	if len(ops) != 2 || ops[0].Name != "llvm.store" || len(ops[0].Operands) != 2 || ops[0].Operands[1] != ld.Operands[0] || ops[1].Name != "llvm.br" {
		return false
	}
	k, _, ok := c.f.Const(ops[0].Operands[0])
	return ok && k == 0
}

func (c *cardsFn) objOf(v string) string {
	k := c.classOf(v)
	if s, ok := strings.CutPrefix(k, "alloc:"); ok && c.allocSmall(s) {
		return s
	}
	return ""
}

// copyType handles a copy tagged go.copytype: it reports whether op has the tag, and rejects
// a tag that names a type with pointers or one that no module describes.
func (c *cardsFn) copyType(b *Block, op *Op, what string, res *cardsResult) bool {
	m := reCopyType.FindStringSubmatch(op.Text)
	if m == nil {
		return false
	}
	d := c.descs[m[1]]
	switch {
	case d == nil:
		res.bad = append(res.bad, fmt.Sprintf("%s: in %s, %s names type %q, which no module describes", c.f.Name, b.Name, what, m[1]))
	case d.ptrdata != 0:
		res.bad = append(res.bad, fmt.Sprintf("%s: in %s, %s names type %q as holding no pointers, but its descriptor has %d bytes of pointer data", c.f.Name, b.Name, what, m[1], d.ptrdata))
	default:
		res.exempt["copy of a type without pointers"]++
	}
	return true
}

// copyCalls: runtime functions that copy memory and mark no card. A call of one copies
// pointers without their cards unless it is tagged with a type without pointers, its
// destination is a stack slot or a global, or its caller is on the allow list.
var copyCalls = map[string]bool{"@runtime.memmove": true, "@runtime.slicecopy": true}

func (c *cardsFn) copyCall(b *Block, op *Op, cal string, res *cardsResult) {
	res.copies++
	if len(op.Operands) > 0 {
		switch c.classOf(op.Operands[0]) {
		case "stack":
			res.exempt["copy into a stack slot"]++
			return
		case "global":
			res.exempt["copy into a global"]++
			return
		}
	}
	if c.copyType(b, op, cal, res) {
		return
	}
	if _, ok := cardsAllow[c.f.Name]; ok {
		res.exempt["copy in a function on the allow list"]++
		return
	}
	res.bad = append(res.bad, fmt.Sprintf("%s: in %s, call to %s: a copy that marks no card, in a function that is not on the allow list (cards_allow.txt)", c.f.Name, b.Name, cal))
}

// reaches reports whether a call to callee is reachable from the entry of f, when a
// conditional branch on a constant takes only its one edge.
func reaches(f *Func, callee_ string) bool {
	if len(f.Blocks) == 0 {
		return false
	}
	seen := map[*Block]bool{}
	work := []*Block{f.Blocks[0]}
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[b] {
			continue
		}
		seen[b] = true
		for _, op := range b.Ops {
			if (op.Name == "llvm.call" || op.Name == "llvm.invoke") && callee(op) == callee_ {
				return true
			}
		}
		succs := b.Succs
		if n := len(b.Ops); n > 0 && b.Ops[n-1].Name == "llvm.cond_br" && len(succs) == 2 && len(b.Ops[n-1].Operands) > 0 {
			if d := f.Def[b.Ops[n-1].Operands[0]]; d != nil && d.Name == "llvm.mlir.constant" {
				switch {
				case strings.HasPrefix(strings.TrimSpace(d.Text), "(true)"):
					succs = succs[:1]
				case strings.HasPrefix(strings.TrimSpace(d.Text), "(false)"):
					succs = succs[1:]
				}
			}
		}
		for _, s := range succs {
			if sb := f.ByName[s.Block]; sb != nil {
				work = append(work, sb)
			}
		}
	}
	return false
}

func (c *cardsFn) events(b *Block, res *cardsResult) []cardEv {
	var evs []cardEv
	for _, op := range b.Ops {
		switch op.Name {
		case "llvm.call", "llvm.invoke":
			cal := callee(op)
			switch cal {
			case "@marmot.card":
				if len(op.Operands) >= 1 {
					n := c.normOf(op.Operands[0])
					evs = append(evs, cardEv{op: op, mark: &n, obj: c.objOf(op.Operands[0])})
				}
				continue
			case "@rt_card_range":
				if len(op.Operands) == 2 {
					n := c.normOf(op.Operands[0])
					l, _, ok := c.f.Const(op.Operands[1])
					if !ok {
						l = 0
					}
					evs = append(evs, cardEv{op: op, mark: &n, rlen: l, obj: c.objOf(op.Operands[0])})
				}
				continue
			}
			if copyCalls[cal] {
				c.copyCall(b, op, cal, res)
			}
			if !noStop[cal] {
				evs = append(evs, cardEv{op: op, stop: true})
			}
		case "llvm.load":
			if x, ok := c.cardMarkOf(op); ok {
				n := c.normOf(x)
				evs = append(evs, cardEv{op: op, mark: &n, obj: c.objOf(x)})
			}
		case "llvm.store":
			m := reStore.FindStringSubmatch("    llvm.store" + op.Text)
			if m == nil || len(op.Operands) != 2 {
				continue
			}
			t, err := parseTT(m[3])
			if err != nil || len(t.ptrs) == 0 {
				continue
			}
			res.stores++
			switch c.classOf(op.Operands[1]) {
			case "stack":
				res.exempt["into a stack slot"]++
				continue
			case "global":
				res.exempt["into a global"]++
				continue
			case "g":
				res.exempt["into the current g"]++
				continue
			}
			if why, ok := c.leavesExempt(op.Operands[0], t); ok {
				res.exempt["value: "+why]++
				continue
			}
			if nc := reNoCard.FindStringSubmatch(op.Text); nc != nil {
				if !rootedTypes[nc[1]] {
					res.bad = append(res.bad, fmt.Sprintf("%s: in %s, store of %s at %s: go.nocard names %q, which is not a type the collector walks at the second stop", c.f.Name, b.Name, m[3], op.Operands[1], nc[1]))
					continue
				}
				res.exempt["value: "+nc[1]]++
				continue
			}
			base := c.normOf(op.Operands[1])
			var ws []norm
			for _, p := range t.ptrs {
				ws = append(ws, norm{base.base, base.off + p})
			}
			evs = append(evs, cardEv{op: op, words: ws, wobj: c.objOf(op.Operands[1]), what: "store of " + m[3]})
		case "llvm.intr.memmove", "llvm.intr.memcpy":
			if len(op.Operands) < 3 {
				continue
			}
			res.copies++
			switch c.classOf(op.Operands[0]) {
			case "stack":
				res.exempt["copy into a stack slot"]++
				continue
			case "global":
				res.exempt["copy into a global"]++
				continue
			}
			if c.copyType(b, op, op.Name, res) {
				continue
			}
			if s := c.f.Def[op.Operands[1]]; s != nil && s.Name == "llvm.mlir.addressof" {
				if m := reAddrSym.FindStringSubmatch(s.Text); m != nil && c.consts[symName(m[1])] {
					// constant data: its pointers point at static data
					res.exempt["copy from a constant global"]++
					continue
				}
			}
			n, _, ok := c.f.Const(op.Operands[2])
			if !ok {
				n = 1
			}
			base := c.normOf(op.Operands[0])
			var ws []norm
			for o := int64(0); o < n; o += tgt.ps {
				ws = append(ws, norm{base.base, base.off + o})
			}
			evs = append(evs, cardEv{op: op, words: ws, wobj: c.objOf(op.Operands[0]), what: fmt.Sprintf("%s of %d bytes", op.Name, n)})
		}
	}
	return evs
}

func (c *cardsFn) check(res *cardsResult) {
	f := c.f
	evs := map[*Block][]cardEv{}
	need := false
	for _, b := range f.Blocks {
		evs[b] = c.events(b, res)
		for _, e := range evs[b] {
			if e.words != nil {
				need = true
			}
		}
	}
	if !need {
		return
	}
	apply := func(s *cardSet, e cardEv) *cardSet {
		switch {
		case e.stop:
			return newEmpty()
		case e.mark != nil:
			if s.top {
				return s
			}
			if e.rlen > 0 {
				s.rng[*e.mark] = max(s.rng[*e.mark], e.rlen)
			} else {
				s.words[*e.mark] = true
			}
			if e.obj != "" {
				s.objs[e.obj] = true
			}
		}
		return s
	}
	// forward: marks since the last stop, on every path
	in := map[*Block]*cardSet{}
	for _, b := range f.Blocks {
		in[b] = newTop()
	}
	in[f.Blocks[0]] = newEmpty()
	outF := func(b *Block) *cardSet {
		s := in[b].clone()
		for _, e := range evs[b] {
			s = apply(s, e)
		}
		return s
	}
	for changed := true; changed; {
		changed = false
		for _, b := range f.Blocks[1:] {
			s := newTop()
			for _, p := range b.Preds {
				s = s.meet(outF(p))
			}
			if len(b.Preds) == 0 {
				s = newEmpty()
			}
			if !s.equal(in[b]) {
				in[b], changed = s, true
			}
		}
	}
	// backward: marks before the next stop, on every path
	outB := map[*Block]*cardSet{}
	for _, b := range f.Blocks {
		outB[b] = newTop()
	}
	inB := func(b *Block) *cardSet {
		s := outB[b].clone()
		for i := len(evs[b]) - 1; i >= 0; i-- {
			s = apply(s, evs[b][i])
		}
		return s
	}
	for changed := true; changed; {
		changed = false
		for i := len(f.Blocks) - 1; i >= 0; i-- {
			b := f.Blocks[i]
			s := newTop()
			if len(b.Succs) == 0 {
				s = newEmpty()
			}
			for _, sc := range b.Succs {
				if t := f.ByName[sc.Block]; t != nil {
					s = s.meet(inB(t))
				}
			}
			if !s.equal(outB[b]) {
				outB[b], changed = s, true
			}
		}
	}
	for _, b := range f.Blocks {
		fw := in[b].clone()
		// backward state after each event: walk back once
		after := make([]*cardSet, len(evs[b]))
		s := outB[b].clone()
		for i := len(evs[b]) - 1; i >= 0; i-- {
			after[i] = s.clone()
			s = apply(s, evs[b][i])
		}
		for i, e := range evs[b] {
			if e.words != nil {
				var miss []int64
				for _, w := range e.words {
					if !fw.covers(w, e.wobj) && !after[i].covers(w, e.wobj) {
						miss = append(miss, w.off)
					}
				}
				if len(miss) == 0 {
					res.covered++
				} else {
					res.bad = append(res.bad, fmt.Sprintf("%s: in %s, %s at %s: no card mark of the words at offsets %v before or after it without a call between", f.Name, b.Name, e.what, e.op.Operands[cardDst(e.op)], miss))
				}
			}
			fw = apply(fw, e)
		}
	}
}

func cardDst(op *Op) int {
	if op.Name == "llvm.store" {
		return 1
	}
	return 0
}

// go.nocard on a store names the type of the stored pointer when codegen skips its card because
// the collector walks every value of that type at the second stop (codegen rootedType).
var reNoCard = regexp.MustCompile(`go\.nocard = "([^"]*)"`)

// rootedTypes: the types codegen rootedType names (*runtime.g, *runtime.sudog).
var rootedTypes = map[string]bool{"*runtime.g": true, "*runtime.sudog": true}

var reAddrSym = regexp.MustCompile(`@("(?:[^"\\]|\\.)*"|[\w.$]+)`)

// runCards checks the files (the modules of one program) and prints a line per file.
func runCards(paths []string) int {
	all, err := checkCards(paths)
	if err != nil {
		fmt.Fprintln(os.Stderr, "check:", err)
		return 2
	}
	st := 0
	for _, path := range paths {
		res := all[path]
		var ks []string
		for k, n := range res.exempt {
			ks = append(ks, fmt.Sprintf("%s %d", k, n))
		}
		sort.Strings(ks)
		for _, b := range res.bad {
			fmt.Printf("%s: %s\n", path, b)
		}
		fmt.Printf("%s: cards: %d functions, %d pointer stores, %d copies, %d covered by a mark, exempt: %s; %d without a card\n",
			path, res.funcs, res.stores, res.copies, res.covered, strings.Join(ks, ", "), len(res.bad))
		if len(res.bad) > 0 {
			st = 1
		}
	}
	return st
}
