package main

// mlir.go: a small reader for the MLIR text marmot emits (llvm dialect plus go dialect ops),
// enough for the go-bce rules: functions, blocks, block arguments, ops with their results,
// operands and successors. It is independent of LLVM and of the backend.

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strings"
)

type Func struct {
	Name   string
	Blocks []*Block
	ByName map[string]*Block
	Def    map[string]*Op    // SSA name -> defining op (nil for block and function args)
	ArgOf  map[string]*Block // block argument name -> its block
	ArgIdx map[string]int    // block argument name -> its position
	FArg   map[string]int    // function argument name -> its position
}

type Block struct {
	Name  string
	Args  []string
	Ops   []*Op
	Succs []Succ // from the terminator
	Preds []*Block
	Index int
}

type Succ struct {
	Block    string
	Operands []string
}

type Op struct {
	Results  []string
	Name     string // e.g. llvm.icmp, go.index
	Text     string // the op text after the name, without the trailing loc(...)
	Operands []string
	Block    *Block
	Pos      int // position in its block
	// RegionValues: SSA names used inside the op's nested regions, which Parse does not
	// read as ops. A checker that follows uses must treat these as unknown uses.
	RegionValues []string
}

var (
	reFunc    = regexp.MustCompile(`^\s*llvm\.func\s+(?:\w+\s+)*@("(?:[^"\\]|\\.)*"|[\w.$]+)\(`)
	reLabel   = regexp.MustCompile(`^\s*\^([\w.$-]+)(?:\((.*)\))?:\s*$`)
	reOp      = regexp.MustCompile(`^\s*(?:((?:%[\w.$-]+(?::\d+)?)(?:\s*,\s*%[\w.$-]+)*)\s*=\s*)?"?([a-z_][\w.]*)"?(.*)$`)
	reValue   = regexp.MustCompile(`%[\w.$-]+`)
	reLoc     = regexp.MustCompile(`\s+loc\([^()]*(\([^()]*\))*[^()]*\)\s*$`)
	reArgName = regexp.MustCompile(`(%[\w.$-]+)\s*:`)
)

// Parse reads all functions with bodies.
func Parse(r io.Reader) ([]*Func, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	var fns []*Func
	var f *Func
	var b *Block
	depth := 0
	var regionOp *Op // the op whose nested region is being skipped
	for sc.Scan() {
		line := sc.Text()
		if i := strings.Index(line, "  // "); i >= 0 {
			line = line[:i]
		}
		if f == nil {
			m := reFunc.FindStringSubmatch(line)
			if m == nil || !strings.HasSuffix(strings.TrimSpace(line), "{") {
				continue
			}
			f = &Func{Name: symName(m[1]), ByName: map[string]*Block{}, Def: map[string]*Op{},
				ArgOf: map[string]*Block{}, ArgIdx: map[string]int{}, FArg: map[string]int{}}
			hdr := line[len(m[0]):]
			if k := strings.Index(hdr, ") "); k >= 0 {
				hdr = hdr[:k]
			}
			for i, a := range reArgName.FindAllStringSubmatch(hdr, -1) {
				f.FArg[a[1]] = i
			}
			b = &Block{Name: "entry"}
			f.Blocks = append(f.Blocks, b)
			f.ByName[b.Name] = b
			depth = 1
			continue
		}
		t := strings.TrimSpace(line)
		// Ops with regions are not used by the go-bce rules; skip their bodies but keep
		// track of nesting so the function end is found.
		if depth > 1 {
			depth += strings.Count(t, "{") - strings.Count(t, "}")
			if regionOp != nil {
				regionOp.RegionValues = append(regionOp.RegionValues, reValue.FindAllString(t, -1)...)
			}
			continue
		}
		if strings.HasPrefix(t, "}") {
			fns = append(fns, f)
			f, b = nil, nil
			continue
		}
		if m := reLabel.FindStringSubmatch(line); m != nil {
			// A label before any op names the entry block itself. A new block here would
			// leave an empty entry with no edge to the rest, and every block would look
			// unreachable.
			if len(f.Blocks) == 1 && len(f.Blocks[0].Ops) == 0 {
				delete(f.ByName, f.Blocks[0].Name)
				f.Blocks = f.Blocks[:0]
			}
			b = &Block{Name: m[1], Index: len(f.Blocks)}
			for i, a := range reArgName.FindAllStringSubmatch(m[2], -1) {
				b.Args = append(b.Args, a[1])
				f.ArgOf[a[1]] = b
				f.ArgIdx[a[1]] = i
			}
			f.Blocks = append(f.Blocks, b)
			f.ByName[b.Name] = b
			continue
		}
		if t == "" || strings.HasPrefix(t, "//") {
			continue
		}
		opensRegion := strings.HasSuffix(t, "{") && !strings.HasSuffix(t, "}")
		if opensRegion {
			depth += strings.Count(t, "{") - strings.Count(t, "}")
		}
		m := reOp.FindStringSubmatch(t)
		if m == nil {
			return nil, fmt.Errorf("%s: cannot read %q", f.Name, t)
		}
		op := &Op{Name: m[2], Text: reLoc.ReplaceAllString(m[3], ""), Block: b, Pos: len(b.Ops)}
		if m[1] != "" {
			for _, r := range strings.Split(m[1], ",") {
				r = strings.TrimSpace(r)
				if i := strings.Index(r, ":"); i >= 0 {
					r = r[:i]
				}
				op.Results = append(op.Results, r)
				f.Def[r] = op
			}
		}
		body := op.Text
		// operands: the values before the type list (the first " : " at nesting level 0)
		if i := typeColon(body); i >= 0 && !strings.HasPrefix(op.Name, "llvm.cond_br") && !strings.HasPrefix(op.Name, "llvm.br") {
			body = body[:i]
		}
		// Successors: every op that names blocks is a terminator with those successors
		// (llvm.br, llvm.cond_br, llvm.switch, go.defer_frame). A missed successor would make
		// blocks look unreachable, and the dominance test answers yes for those.
		if strings.Contains(op.Text, "^") {
			var succs []Succ
			succs, body = successors(op.Text)
			b.Succs = append(b.Succs, succs...)
		}
		op.Operands = reValue.FindAllString(body, -1)
		b.Ops = append(b.Ops, op)
		regionOp = nil
		if opensRegion && depth > 1 {
			regionOp = op
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for _, f := range fns {
		for _, b := range f.Blocks {
			// Fail closed: a terminator this reader does not know may have successors it
			// does not see.
			if n := len(b.Ops); n == 0 || !knownTerminator[b.Ops[n-1].Name] {
				last := "nothing"
				if n > 0 {
					last = b.Ops[n-1].Name
				}
				return nil, fmt.Errorf("%s: block %s ends in %s, not a known terminator", f.Name, b.Name, last)
			}
			for _, s := range b.Succs {
				if t := f.ByName[s.Block]; t != nil {
					t.Preds = append(t.Preds, b)
				}
			}
		}
	}
	return fns, nil
}

// symName decodes a symbol as the MLIR printer writes it: a quoted name escapes bytes as \XX
// (two hex digits), so a generic instance's middle dot is \C2\B7 in the text and raw bytes
// in a pass's report.
func symName(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	s = s[1 : len(s)-1]
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]):
			b.WriteByte(unhex(s[i+1])<<4 | unhex(s[i+2]))
			i += 2
		case s[i] == '\\' && i+1 < len(s) && s[i+1] == '\\':
			b.WriteByte('\\')
			i++
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func isHex(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

// successors reads the ^block(operands : types) references of a terminator's text, with
// balanced brackets (operand types such as !llvm.struct<(ptr, i64)> hold parentheses), and
// returns them with the text that remains once they are cut out (the op's own operands).
func successors(text string) ([]Succ, string) {
	var out []Succ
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
		for j < len(text) && (isNameByte(text[j])) {
			j++
		}
		s := Succ{Block: text[i+1 : j]}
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
			if c := typeColon(ops); c >= 0 {
				ops = ops[:c]
			}
			s.Operands = reValue.FindAllString(ops, -1)
			j = k + 1
		}
		out = append(out, s)
		i = j - 1
	}
	return out, rest.String()
}

func isNameByte(c byte) bool {
	return c == '_' || c == '.' || c == '$' || c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// knownTerminator lists the terminators marmot emits inside functions. Those with successors
// name them as ^blocks, which Parse reads.
var knownTerminator = map[string]bool{
	"llvm.br": true, "llvm.cond_br": true, "llvm.switch": true, "go.defer_frame": true,
	"llvm.return": true, "llvm.unreachable": true, "go.panic": true,
}

// typeColon finds the " : " that starts an op's type list, outside brackets and quotes.
func typeColon(s string) int {
	depth := 0
	inq := false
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

// Const returns the integer value of an `llvm.mlir.constant(N : iK)`, and its type.
var reConst = regexp.MustCompile(`^\s*\((-?\d+)\s*:\s*(i\d+)\)`)

func (f *Func) Const(v string) (int64, string, bool) {
	op := f.Def[v]
	if op == nil || op.Name != "llvm.mlir.constant" {
		return 0, "", false
	}
	m := reConst.FindStringSubmatch(op.Text)
	if m == nil {
		return 0, "", false
	}
	var n int64
	fmt.Sscan(m[1], &n)
	return n, m[2], true
}
