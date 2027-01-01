package ssacheck

// Big values (internal/codegen bigval.go): a struct or array value over 256 bytes has as its
// register form a pointer to a copy that nothing writes after it is made. Copies are made
// only where needed (a load from memory), so a write through that pointer would change
// every SSA value sharing the copy. The check reads the function's MLIR, as emitted:
//
//	roots     each temp the load path made (the copy), with one allowed write: the
//	          memmove that fills it; each big-typed parameter, with none (the caller's copy)
//	derive    llvm.getelementptr, go.index, llvm.select, llvm.insertvalue and
//	          llvm.extractvalue (the pointer stays tracked inside an aggregate), successor
//	          operands to block arguments (phis of big values)
//	harmless  llvm.load through it, the source of a memmove, comparisons, an argument of a
//	          Go function, a func value or an interface method (whose own big parameters
//	          are checked as roots in their bodies)
//	reject    any other write (store into it, memset, a second memmove into it), the pointer
//	          stored as a value, returned, or passed to runtime or C code, any other use
//
// Calls to runtime functions are rejected unless listed in readOnlyRuntime, with the
// argument positions they only read.

import (
	"fmt"
	"regexp"
	"strings"
)

// readOnlyRuntime: runtime entry points that only read through the listed argument
// positions (nil: every position).
var readOnlyRuntime = map[string][]int{
	// typeequal(t, p, q) compares *p and *q (lib/src/runtime/alg.go): loads only.
	"runtime.typeequal": {1, 2},
	// The generic map entry points take the key by pointer (lib/src/runtime/map.go):
	// they hash it, compare it and copy it into a slot (typedmemmove from it), and
	// keep no pointer to it. The map and type operands are not big values.
	"runtime.mapaccess1": {2},
	"runtime.mapaccess2": {2},
	"runtime.mapassign":  {2},
	"runtime.mapdelete":  {2},
	// chansend1(c, elem) copies *elem into the buffer or to a receiver
	// (typedmemmove from it); a blocked sender's elem is read by the receiver
	// while the sender waits. chanrecv1 and chanrecv2 write their elem: not listed.
	"runtime.chansend1": {1},
	// The barrier calls (runtime/core/src/gc.c) read the old and new pointer
	// words of a copy: rt_wb_range(dst, src, n) shades them, rt_wbmove copies
	// src over dst. A big value is a source (wb.go wbCopy, wbMove).
	"rt_wb_range": {1},
	"rt_wbmove":   {1},
	// rt_card_range(dst, n) dirties the cards of dst's words and reads no
	// memory: a big value given as dst (wb.go cardRange after load copies it
	// into a heap temporary) is not written.
	"rt_card_range": {0},
}

var (
	reBVLabel = regexp.MustCompile(`^\s*\^([\w.$-]+)(?:\((.*)\))?:`)
	reBVArg   = regexp.MustCompile(`(%[\w.$-]+)\s*:`)
	reBVIndex = regexp.MustCompile(`\[([0-9, ]+)\]\s*$`)
	// A direct call may name a calling convention first (preserve_allcc @rt_wb_range).
	reBVCall = regexp.MustCompile(`^\s*(?:[a-z_]+cc\s+)?@("(?:[^"\\]|\\.)*"|[\w.$-]+)\(`)
)

type bvOp struct {
	results  []string
	name     string
	text     string
	operands []string // the op's own operands, in order
	succs    []bvSucc
}

type bvSucc struct {
	block    string
	operands []string
}

// BigVal checks one function's MLIR text (prologue, body and cold code, without the header).
// temps are the copies made in it, params the big-typed parameters. It returns the number of
// roots checked and the reasons for each rejected one.
func BigVal(fn, text string, temps, params []string) (int, []string) {
	ops, blockArgs, err := bvParse(text)
	if err != nil {
		return 0, []string{fmt.Sprintf("%s: %v", fn, err)}
	}
	uses := make(map[string][]*bvOp, len(ops))
	defs := make(map[string]*bvOp, len(ops))
	for _, op := range ops {
		for _, r := range op.results {
			defs[r] = op
		}
		add := func(v string) {
			if us := uses[v]; len(us) == 0 || us[len(us)-1] != op {
				uses[v] = append(us, op)
			}
		}
		for _, v := range op.operands {
			add(v)
		}
		for _, s := range op.succs {
			for _, v := range s.operands {
				add(v)
			}
		}
	}
	var bad []string
	check := func(root string, writes int) {
		if why := bvFollow(root, writes, uses, defs, blockArgs); why != "" {
			bad = append(bad, fmt.Sprintf("%s: big value %s: %s", fn, root, why))
		}
	}
	for _, t := range temps {
		check(t, 1)
	}
	for _, p := range params {
		check(p, 0)
	}
	return len(temps) + len(params), bad
}

// bvItem is a value that carries the pointer: the value itself (path ""), or the element at
// index path path (as "2" or "1,0") of an aggregate value.
type bvItem struct{ v, path string }

func bvFollow(root string, writes int, uses map[string][]*bvOp, defs map[string]*bvOp, blockArgs map[string][]string) string {
	seen := map[bvItem]bool{{root, ""}: true}
	work := []bvItem{{root, ""}}
	derive := func(v, path string) {
		if it := (bvItem{v, path}); !seen[it] {
			seen[it] = true
			work = append(work, it)
		}
	}
	for len(work) > 0 {
		it := work[len(work)-1]
		work = work[:len(work)-1]
		v, path := it.v, it.path
		for _, op := range uses[v] {
			pos := -1
			for i, o := range op.operands {
				if o == v {
					pos = i
					break
				}
			}
			switch op.name {
			case "llvm.load", "llvm.icmp", "go.nil_check":
			case "llvm.getelementptr", "go.index", "llvm.select":
				for _, r := range op.results {
					derive(r, path)
				}
			case "llvm.insertvalue", "llvm.extractvalue":
				// The pointer stays tracked inside an aggregate (a multi-value result) at its
				// index path: a later store or return of the aggregate rejects, and only the
				// element that holds it is the pointer again when extracted. Other elements
				// (the key next to a map value in a range tuple) are not.
				idx, ok := bvIndex(op.text)
				if !ok {
					for _, r := range op.results {
						derive(r, path)
					}
					continue
				}
				for _, r := range op.results {
					switch {
					case op.name == "llvm.insertvalue" && pos == 0:
						derive(r, bvJoin(idx, path))
					case op.name == "llvm.insertvalue":
						if path != idx && !strings.HasPrefix(path, idx+",") {
							derive(r, path) // not overwritten
						}
					case path == idx:
						derive(r, "")
					case strings.HasPrefix(path, idx+","):
						derive(r, path[len(idx)+1:])
					case path == "":
						derive(r, "")
					}
				}
			case "llvm.intr.memmove", "llvm.intr.memcpy":
				if pos == 0 {
					if v != root || writes == 0 {
						return "written by " + op.name
					}
					writes--
				}
			case "llvm.store":
				if pos == 0 && path == "1" && bvSelectSend(op, defs, uses) {
					continue // the value of a select send case: selectgo reads it
				}
				if pos == 0 {
					return "its pointer is stored as a value"
				}
				return "stored into"
			case "llvm.br", "llvm.cond_br", "llvm.switch":
				// A branch on a value read out of the copy writes nothing; successor operands
				// carry the pointer on.
				for _, s := range op.succs {
					for j, o := range s.operands {
						if o == v {
							args := blockArgs[s.block]
							if j >= len(args) {
								return "a successor operand without a block argument"
							}
							derive(args[j], path)
						}
					}
				}
			case "go.iface_call":
				// An interface method: Go code, whose big parameters are roots in its own body.
				if pos == 0 {
					return "the receiver word of an interface call"
				}
			case "llvm.call":
				m := reBVCall.FindStringSubmatch(op.text)
				if m == nil {
					// A func value or method value: the target is Go code marmot compiles,
					// whose big parameters are checked as roots in its own body. The callee
					// operand itself is not a big value.
					if pos == 0 {
						return "the callee of an indirect call"
					}
					continue
				}
				callee := strings.Trim(m[1], `"`)
				if isGoFunc(callee) {
					continue
				}
				ro, ok := readOnlyRuntime[callee]
				if !ok {
					return "an argument of runtime or C function " + callee
				}
				if ro != nil {
					for i, o := range op.operands {
						if o == v && !containsInt(ro, i) {
							return fmt.Sprintf("argument %d of %s, which may write it", i, callee)
						}
					}
				}
			default:
				return "used by " + op.name + ", an op this rule does not know: add it to the rule if it writes no memory"
			}
		}
	}
	return ""
}

// bvSelectSend reports whether store op puts a select send case into a cases array: the stored
// aggregate is a case {chan, elem, 1} (chanmap.go selectStmt, tScase), the destination is an
// element of a stack array, and that array is only filled by stores and passed to
// runtime.selectgo. selectgo only reads through the elem of a send case (it pushes from it, or
// a receiver copies from it while the sender is parked in the select); it writes only through
// the elem of a receive case, whose flag is 0.
func bvSelectSend(op *bvOp, defs map[string]*bvOp, uses map[string][]*bvOp) bool {
	if len(op.operands) != 2 || !strings.Contains(op.text, "!llvm.struct<(ptr, ptr, i8)>") {
		return false
	}
	flag := ""
	for agg := op.operands[0]; flag == ""; {
		d := defs[agg]
		if d == nil || d.name != "llvm.insertvalue" || len(d.operands) != 2 {
			return false
		}
		if idx, ok := bvIndex(d.text); ok && idx == "2" {
			flag = d.operands[0]
		} else {
			agg = d.operands[1]
		}
	}
	if c := defs[flag]; c == nil || c.name != "llvm.mlir.constant" || !strings.HasPrefix(strings.TrimSpace(c.text), "(1 : i8)") {
		return false
	}
	base := op.operands[1] // case 0 may be stored at the array itself
	if g := defs[base]; g != nil && g.name == "llvm.getelementptr" && len(g.operands) > 0 {
		base = g.operands[0]
	}
	if a := defs[base]; a == nil || a.name != "llvm.alloca" {
		return false
	}
	called := false
	for _, u := range uses[base] {
		switch {
		case u.name == "llvm.store" && len(u.operands) == 2 && u.operands[1] == base && u.operands[0] != base:
		case u.name == "llvm.getelementptr" && len(u.results) == 1:
			for _, s := range uses[u.results[0]] {
				if s.name != "llvm.store" || len(s.operands) != 2 || s.operands[1] != u.results[0] || s.operands[0] == u.results[0] {
					return false
				}
			}
		case u.name == "llvm.call":
			m := reBVCall.FindStringSubmatch(u.text)
			if m == nil || strings.Trim(m[1], `"`) != "runtime.selectgo" || len(u.operands) == 0 || u.operands[0] != base {
				return false
			}
			called = true
		default:
			return false
		}
	}
	return called
}

// bvIndex reads the index path of an llvm.insertvalue or llvm.extractvalue ("%a[1, 0]" gives
// "1,0").
func bvIndex(text string) (string, bool) {
	if i := typeColonAt(text); i >= 0 {
		text = text[:i]
	}
	m := reBVIndex.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	return strings.ReplaceAll(m[1], " ", ""), true
}

func bvJoin(a, b string) string {
	if b == "" {
		return a
	}
	return a + "," + b
}

// isGoFunc: a symbol of Go code marmot compiles (package-qualified), not the runtime's.
func isGoFunc(s string) bool {
	if !strings.Contains(s, ".") || strings.HasPrefix(s, "rt_") || strings.HasPrefix(s, "llvm.") {
		return false
	}
	return !strings.HasPrefix(s, "runtime.") && !strings.HasPrefix(s, "internal/runtime/")
}

func containsInt(l []int, x int) bool {
	for _, y := range l {
		if y == x {
			return true
		}
	}
	return false
}

// bvParse reads the ops of a function body: one op per line, nested regions skipped (their
// lines count as uses of any value they name, through the op that opens them).
func bvParse(text string) ([]*bvOp, map[string][]string, error) {
	var ops []*bvOp
	var free []bvOp
	var vals []string
	values := func(s string) []string {
		if cap(vals)-len(vals) < 32 {
			vals = make([]string, 0, 1024)
		}
		n := len(vals)
		vals = bvValues(vals, s)
		return vals[n:len(vals):len(vals)]
	}
	blockArgs := map[string][]string{}
	depth := 0
	var region *bvOp
	for line := range strings.SplitSeq(text, "\n") {
		t := strings.TrimSpace(line)
		if i := strings.Index(t, "  // "); i >= 0 {
			t = strings.TrimSpace(t[:i])
		}
		if t == "" || strings.HasPrefix(t, "//") {
			continue
		}
		if depth > 0 {
			depth += strings.Count(t, "{") - strings.Count(t, "}")
			if region != nil {
				region.operands = bvValues(region.operands, t)
			}
			continue
		}
		if strings.HasPrefix(t, "^") {
			if m := reBVLabel.FindStringSubmatch(t); m != nil {
				for _, a := range reBVArg.FindAllStringSubmatch(m[2], -1) {
					blockArgs[m[1]] = append(blockArgs[m[1]], a[1])
				}
				continue
			}
		}
		results, name, rest, ok := bvOpMatch(t)
		if !ok {
			return nil, nil, fmt.Errorf("cannot read %q", t)
		}
		if len(free) == 0 {
			free = make([]bvOp, 256)
		}
		op := &free[0]
		free = free[1:]
		op.name, op.text = name, rest
		op.results = values(results)
		body := op.text
		if strings.Contains(body, "^") {
			op.succs, body = bvSuccessors(body)
		}
		if i := typeColonAt(body); i >= 0 {
			body = body[:i]
		}
		op.operands = values(body)
		ops = append(ops, op)
		region = nil
		if strings.HasSuffix(t, "{") && !strings.HasSuffix(t, "}") {
			depth += strings.Count(t, "{") - strings.Count(t, "}")
			region = op
		}
	}
	return ops, blockArgs, nil
}

// bvWord reports whether c can be in the name of a value: [\w.$-].
func bvWord(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c == '_' || c == '.' || c == '$' || c == '-'
}

// bvSpace returns the index of the first byte of s from i that is no space.
func bvSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] >= '\t' && s[i] <= '\r' && s[i] != '\v') {
		i++
	}
	return i
}

// bvValue returns the end of the value name (%[\w.$-]+) at s[i:], or i when
// there is none.
func bvValue(s string, i int) int {
	if i >= len(s) || s[i] != '%' {
		return i
	}
	j := i + 1
	for j < len(s) && bvWord(s[j]) {
		j++
	}
	if j == i+1 {
		return i
	}
	return j
}

// bvValues appends the value names in s to dst, in order.
func bvValues(dst []string, s string) []string {
	for i := 0; i < len(s); {
		k := strings.IndexByte(s[i:], '%')
		if k < 0 {
			break
		}
		i += k
		j := bvValue(s, i)
		if j > i {
			dst = append(dst, s[i:j])
		}
		i = max(j, i+1)
	}
	return dst
}

// bvOpMatch reads op line t: the results ("" when there are none), the op
// name and the rest of the line. The check reads every line of every
// function with a big value, and regular expressions took a tenth of the
// front end's time for a tuios -release build. bigval_prefix_test.go has the
// expressions that this and bvValues stand for.
func bvOpMatch(t string) (results, name, rest string, ok bool) {
	i := bvSpace(t, 0)
	if first := i; bvValue(t, i) > i {
		for {
			i = bvValue(t, i)
			end := i
			i = bvSpace(t, i)
			if i < len(t) && t[i] == ',' {
				if i = bvSpace(t, i+1); bvValue(t, i) > i {
					continue
				}
				return "", "", "", false
			}
			if i == len(t) || t[i] != '=' {
				return "", "", "", false
			}
			results = t[first:end]
			i = bvSpace(t, i+1)
			break
		}
	}
	if i < len(t) && t[i] == '"' {
		i++
	}
	if i == len(t) || t[i] != '_' && (t[i] < 'a' || t[i] > 'z') {
		return "", "", "", false
	}
	j := i + 1
	for j < len(t) && bvWord(t[j]) && t[j] != '$' && t[j] != '-' {
		j++
	}
	name = t[i:j]
	if j < len(t) && t[j] == '"' {
		j++
	}
	return results, name, t[j:], true
}

// typeColonAt finds the " : " that starts an op's type list, outside brackets and quotes.
func typeColonAt(s string) int {
	depth, inq := 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			inq = !inq
		case inq:
		case c == '(' || c == '[' || c == '{' || c == '<':
			depth++
		case c == ')' || c == ']' || c == '}' || c == '>':
			depth--
		case c == ':' && depth == 0 && i > 0 && s[i-1] == ' ' && i+1 < len(s) && s[i+1] == ' ':
			return i
		}
	}
	return -1
}

func bvSuccessors(text string) ([]bvSucc, string) {
	var out []bvSucc
	var rest strings.Builder
	inq := false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '"' {
			inq = !inq
		}
		if inq || c != '^' {
			rest.WriteByte(c)
			continue
		}
		j := i + 1
		for j < len(text) && (text[j] == '_' || text[j] == '.' || text[j] == '$' || text[j] == '-' ||
			text[j] >= '0' && text[j] <= '9' || text[j] >= 'a' && text[j] <= 'z' || text[j] >= 'A' && text[j] <= 'Z') {
			j++
		}
		s := bvSucc{block: text[i+1 : j]}
		if j < len(text) && text[j] == '(' {
			depth, k := 0, j
			for ; k < len(text); k++ {
				switch text[k] {
				case '(', '<', '[', '{':
					depth++
				case ')', '>', ']', '}':
					depth--
				}
				if depth == 0 {
					break
				}
			}
			ops := text[j+1 : min(k, len(text))]
			if c := typeColonAt(ops); c >= 0 {
				ops = ops[:c]
			}
			s.operands = bvValues(nil, ops)
			j = k + 1
		}
		out = append(out, s)
		i = j - 1
	}
	return out, rest.String()
}
