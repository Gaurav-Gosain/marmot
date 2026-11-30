package main

// escape.go: an independent re-check of go-escape (backend/lib/Dialect/Go/Escape.cpp) on real
// compiler output, by the use table of verify/lean/Escape.lean. It reads the go dialect MLIR
// before and after the pass. The pass's decisions are visible in its output, so it needs no
// report:
//   - an allocation op (go.new, go.box, go.make_closure, go.make_slice) that gained the
//     stack attribute: the checker follows the uses of its result and rejects it when a
//     tainted value reaches a store's value operand, a sink, a call argument without the
//     go.noescape contract, or (for an allocation in a CFG cycle) a block argument or a defer;
//   - go.noescape on parameters of defined functions (the summaries callers rely on): the
//     set of claims must hold under itself (a greatest fixpoint is checked by checking that
//     each claim holds when all claims are assumed), with the stricter summary rule that a
//     pointer comparison against anything but null escapes.
// Trusted: go.noescape and llvm.nocapture on declarations (the contract of code outside the
// module, Escape.lean's "trusted" clause), and the C library functions the pass names.
// Change detector: the ops of each block must be the same before and after (the pass only
// adds attributes); every stack attribute the pass added is checked; one it removed is an
// error. Object and frame size limits are not checked (they do not affect safety).

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

var reStackAttr = regexp.MustCompile(`(^|\s)stack(\s|$)`)

// allocOps are the ops go-escape may move to the stack.
var allocOps = map[string]bool{"go.new": true, "go.box": true, "go.make_closure": true, "go.make_slice": true}

func hasStack(op *Op) bool {
	if !allocOps[op.Name] {
		return false
	}
	t := op.Text
	if i := typeColon(t); i >= 0 {
		t = t[:i]
	}
	if i := strings.Index(t, " {"); i >= 0 { // attr-dict
		t = t[:i]
	}
	return reStackAttr.MatchString(t)
}

// Sig is what the checker knows of a function's parameters.
type Sig struct {
	Defined  bool
	NoEscape []bool // go.noescape or llvm.nocapture on parameter i
}

// cLibNoEscape: C library functions that only read or write through their pointers.
var cLibNoEscape = map[string]bool{"memmove": true, "memcpy": true, "memset": true, "memcmp": true, "bcmp": true, "strlen": true}

// readSigs reads the parameter attributes of every llvm.func, defined or declared.
func readSigs(text string) map[string]*Sig {
	sigs := map[string]*Sig{}
	for line := range strings.SplitSeq(text, "\n") {
		m := reFunc.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}
		name := symName(line[m[2]:m[3]])
		rest := line[m[1]:] // after the opening (
		depth, inq, end := 1, false, -1
		for i := 0; i < len(rest) && end < 0; i++ {
			switch c := rest[i]; {
			case c == '"':
				inq = !inq
			case inq:
			case c == '(' || c == '<' || c == '[' || c == '{':
				depth++
			case c == ')' || c == '>' || c == ']' || c == '}':
				depth--
				if depth == 0 {
					end = i
				}
			}
		}
		if end < 0 {
			continue
		}
		s := &Sig{Defined: strings.HasSuffix(strings.TrimSpace(line), "{")}
		for _, a := range splitArgs(rest[:end]) {
			if strings.TrimSpace(a) == "..." {
				continue
			}
			s.NoEscape = append(s.NoEscape, strings.Contains(a, "go.noescape") || strings.Contains(a, "llvm.nocapture"))
		}
		sigs[name] = s
	}
	return sigs
}

// splitArgs splits s at commas outside brackets and quotes.
func splitArgs(s string) []string {
	var out []string
	depth, inq, start := 0, false, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			inq = !inq
		case inq:
		case c == '(' || c == '<' || c == '[' || c == '{':
			depth++
		case c == ')' || c == '>' || c == ']' || c == '}':
			depth--
		case c == ',' && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if strings.TrimSpace(s[start:]) != "" {
		out = append(out, s[start:])
	}
	return out
}

var reCallee = regexp.MustCompile(`^\s*@("(?:[^"\\]|\\.)*"|[\w.$]+)\(`)

// cyclic returns the blocks of f that lie on a CFG cycle (a strongly connected component
// with more than one block, or a block with an edge to itself).
func cyclic(f *Func) map[*Block]bool {
	index, low := map[*Block]int{}, map[*Block]int{}
	on := map[*Block]bool{}
	var stack []*Block
	out := map[*Block]bool{}
	n := 0
	var visit func(b *Block)
	visit = func(b *Block) {
		index[b], low[b] = n, n
		n++
		stack = append(stack, b)
		on[b] = true
		for _, s := range b.Succs {
			t := f.ByName[s.Block]
			if t == nil {
				continue
			}
			if t == b {
				out[b] = true
			}
			if _, ok := index[t]; !ok {
				visit(t)
				low[b] = min(low[b], low[t])
			} else if on[t] {
				low[b] = min(low[b], index[t])
			}
		}
		if low[b] == index[b] {
			var scc []*Block
			for {
				t := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				on[t] = false
				scc = append(scc, t)
				if t == b {
					break
				}
			}
			if len(scc) > 1 {
				for _, t := range scc {
					out[t] = true
				}
			}
		}
	}
	for _, b := range f.Blocks {
		if _, ok := index[b]; !ok {
			visit(b)
		}
	}
	return out
}

type escChecker struct {
	sigs map[string]*Sig
	uses map[*Func]map[string][]*Op // SSA name -> ops that use it (operands, successor operands, regions)
}

func usesOf(f *Func) map[string][]*Op {
	u := map[string][]*Op{}
	for _, b := range f.Blocks {
		for _, op := range b.Ops {
			seen := map[string]bool{}
			add := func(v string) {
				if !seen[v] {
					seen[v] = true
					u[v] = append(u[v], op)
				}
			}
			for _, v := range op.Operands {
				add(v)
			}
			for _, s := range b.Succs {
				if op.Pos == len(b.Ops)-1 {
					for _, v := range s.Operands {
						add(v)
					}
				}
			}
			for _, v := range op.RegionValues {
				add(v)
			}
		}
	}
	return u
}

func (c *escChecker) paramNoEscape(callee string, i int) bool {
	if cLibNoEscape[callee] {
		return true
	}
	s := c.sigs[callee]
	return s != nil && i < len(s.NoEscape) && s.NoEscape[i]
}

// escapes follows root's uses in f; "" when it does not escape, else the first use that
// lets it escape.
func (c *escChecker) escapes(f *Func, root string, inCycle, forSummary bool) string {
	uses := c.uses[f]
	seen := map[string]bool{root: true}
	work := []string{root}
	taint := func(v string) {
		if !seen[v] {
			seen[v] = true
			work = append(work, v)
		}
	}
	for len(work) > 0 {
		v := work[len(work)-1]
		work = work[:len(work)-1]
		for _, op := range uses[v] {
			if why := c.use(f, op, v, inCycle, forSummary, taint); why != "" {
				return fmt.Sprintf("%s flows into %s in ^%s (%s)", v, op.Name, op.Block.Name, why)
			}
		}
	}
	return ""
}

// use applies the use table to one use of tainted v by op; "" when harmless.
func (c *escChecker) use(f *Func, op *Op, v string, inCycle, forSummary bool, taint func(string)) string {
	if slices.Contains(op.RegionValues, v) {
		return "used inside a nested region"
	}
	derive := func() string {
		for _, r := range op.Results {
			taint(r)
		}
		return ""
	}
	switch op.Name {
	case "llvm.load", "go.nil_check", "go.str_to_bytes", "go.str_concat", "go.map_lookup", "go.map_delete",
		"llvm.intr.memcpy", "llvm.intr.memmove", "llvm.intr.memset", "llvm.intr.lifetime.start", "llvm.intr.lifetime.end":
		return ""
	case "llvm.store":
		if len(op.Operands) > 0 && op.Operands[0] == v {
			return "stored as a value"
		}
		return ""
	case "llvm.icmp":
		if !forSummary {
			return ""
		}
		for _, o := range op.Operands {
			if o != v {
				if d := f.Def[o]; d != nil && d.Name == "llvm.mlir.zero" {
					return ""
				}
				return "compared (summary rule)"
			}
		}
		return "compared with itself (summary rule)"
	case "llvm.select":
		if len(op.Operands) > 0 && op.Operands[0] == v && !slices.Contains(op.Operands[1:], v) {
			return "" // the condition only
		}
		return derive()
	case "llvm.getelementptr", "llvm.extractvalue", "llvm.insertvalue",
		"go.index", "go.slice", "go.make_iface", "go.box", "go.make_closure":
		return derive()
	case "go.type_assert":
		// The value is derived; the comma-ok bit (an i1) carries no address.
		if len(op.Results) > 0 {
			taint(op.Results[0])
		}
		return ""
	case "go.bytes_to_str":
		if reStackAttrLike("nocopy", op.Text) {
			return derive()
		}
		return ""
	case "go.defer":
		if inCycle {
			return "deferred in a cycle"
		}
		return ""
	case "llvm.br", "llvm.cond_br", "llvm.switch":
		if inCycle {
			return "block argument of an allocation in a cycle"
		}
		passed := false
		for _, s := range op.Block.Succs {
			t := f.ByName[s.Block]
			for j, o := range s.Operands {
				if o == v {
					passed = true
					if t == nil || j >= len(t.Args) {
						return "successor operand without a block argument"
					}
					taint(t.Args[j])
				}
			}
		}
		if slices.Contains(op.Operands, v) || !passed {
			return "not a successor operand"
		}
		return ""
	case "llvm.call":
		m := reCallee.FindStringSubmatch(op.Text)
		if m == nil {
			return "indirect call"
		}
		callee := symName(m[1])
		if _, ok := c.sigs[callee]; !ok && !cLibNoEscape[callee] {
			return "call of an unknown function"
		}
		for j, o := range op.Operands {
			if o == v && !c.paramNoEscape(callee, j) {
				return fmt.Sprintf("argument %d of @%s, no go.noescape", j, callee)
			}
		}
		return ""
	}
	return "unknown use"
}

func reStackAttrLike(word, text string) bool {
	if i := typeColon(text); i >= 0 {
		text = text[:i]
	}
	return slices.Contains(strings.Fields(text), word)
}

// EscapeResult is the outcome of one -escape check.
type EscapeResult struct {
	Stack, Summaries, Trusted int
	Bad                       []string
}

// CheckEscape compares the MLIR before and after go-escape.
func CheckEscape(beforePath, afterPath string) (*EscapeResult, error) {
	bt, err := os.ReadFile(beforePath)
	if err != nil {
		return nil, err
	}
	at, err := os.ReadFile(afterPath)
	if err != nil {
		return nil, err
	}
	bfs, err := Parse(strings.NewReader(string(bt)))
	if err != nil {
		return nil, err
	}
	afs, err := Parse(strings.NewReader(string(at)))
	if err != nil {
		return nil, err
	}
	af := map[string]*Func{}
	for _, f := range afs {
		af[f.Name] = f
	}
	c := &escChecker{sigs: readSigs(string(at)), uses: map[*Func]map[string][]*Op{}}
	res := &EscapeResult{}
	for _, s := range c.sigs {
		if !s.Defined {
			for _, ne := range s.NoEscape {
				if ne {
					res.Trusted++
				}
			}
		}
	}
	for _, f := range afs {
		c.uses[f] = usesOf(f)
	}
	// The summaries: every claim must hold when all claims are assumed.
	for _, f := range afs {
		s := c.sigs[f.Name]
		if s == nil {
			return nil, fmt.Errorf("%s: no signature read", f.Name)
		}
		names := make([]string, len(s.NoEscape))
		for a, i := range f.FArg {
			if i < len(names) {
				names[i] = a
			}
		}
		for i, ne := range s.NoEscape {
			if !ne {
				continue
			}
			res.Summaries++
			if names[i] == "" {
				res.Bad = append(res.Bad, fmt.Sprintf("%s: parameter %d has go.noescape but no name", f.Name, i))
				continue
			}
			if why := c.escapes(f, names[i], false, true); why != "" {
				res.Bad = append(res.Bad, fmt.Sprintf("%s: go.noescape on parameter %d does not hold: %s", f.Name, i, why))
			}
		}
	}
	// The decisions: allocations that gained the stack attribute.
	for _, bf := range bfs {
		g := af[bf.Name]
		if g == nil {
			return nil, fmt.Errorf("function %s missing after go-escape", bf.Name)
		}
		if len(g.Blocks) != len(bf.Blocks) {
			return nil, fmt.Errorf("%s: %d blocks before go-escape, %d after", bf.Name, len(bf.Blocks), len(g.Blocks))
		}
		cyc := cyclic(g)
		for bi, b := range bf.Blocks {
			gb := g.Blocks[bi]
			if len(gb.Ops) != len(b.Ops) {
				return nil, fmt.Errorf("%s ^%s: %d ops before go-escape, %d after", bf.Name, b.Name, len(b.Ops), len(gb.Ops))
			}
			for oi, op := range b.Ops {
				gop := gb.Ops[oi]
				if gop.Name != op.Name {
					return nil, fmt.Errorf("%s ^%s op %d: %s before go-escape, %s after", bf.Name, b.Name, oi, op.Name, gop.Name)
				}
				was, is := hasStack(op), hasStack(gop)
				switch {
				case was && !is:
					res.Bad = append(res.Bad, fmt.Sprintf("%s ^%s op %d: %s lost its stack attribute", bf.Name, b.Name, oi, op.Name))
				case !was && is:
					res.Stack++
					if len(gop.Results) != 1 {
						res.Bad = append(res.Bad, fmt.Sprintf("%s ^%s op %d: %s on the stack has %d results", bf.Name, b.Name, oi, op.Name, len(gop.Results)))
						continue
					}
					if why := c.escapes(g, gop.Results[0], cyc[gb], false); why != "" {
						res.Bad = append(res.Bad, fmt.Sprintf("%s ^%s op %d: %s %s put on the stack, but %s", bf.Name, b.Name, oi, op.Name, gop.Results[0], why))
					}
				}
			}
		}
	}
	return res, nil
}
