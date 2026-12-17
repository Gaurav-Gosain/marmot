package model

// pins: source pinning of the transcriptions. Each model in this directory, and each Lean file in
// verify/lean that transcribes runtime code, follows functions of runtime/core or lib/src/runtime
// by hand. pins.txt names every such function with a hash of its text. TestPins fails when the
// text changes, so the model is read again against the new code before the hash is updated.
//
// The hash is over tokens: comments are dropped and whitespace between tokens does not count,
// so a reformat does not fire; string literals are kept whole. C functions are found by
// scanning the file at brace depth 0; Go functions with go/parser. A C function whose body has
// preprocessor conditionals is marked "pp" in pins.txt: the model follows one branch (the
// branch for the host), and the mark says so. TestPinsCover: every function of a pinned file
// that the model's header comment names is pinned, and every runtime file the header names has
// a pin. TestProbeShape checks the probe loops of map.go structurally instead (Probe.lean).

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// repoRoot is the source root the pins are checked against; MARMOT_PIN_ROOT overrides it.
func repoRoot(t *testing.T) string {
	if r := os.Getenv("MARMOT_PIN_ROOT"); r != "" {
		return r
	}
	r, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

type pin struct {
	line   int
	model  string // relative to verify/
	source string // relative to the repo root
	fn     string
	hash   string
	pp     bool
	stale  bool // changed after the model was last checked against it: review pending
}

func readPins(t *testing.T) []pin {
	f, err := os.Open("pins.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var ps []pin
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		l := strings.TrimSpace(sc.Text())
		if l == "" || l[0] == '#' {
			continue
		}
		fs := strings.Fields(l)
		if len(fs) < 4 {
			t.Fatalf("pins.txt:%d: want MODEL SOURCE FUNC HASH [pp] [stale], got %q", n, l)
		}
		p := pin{line: n, model: fs[0], source: fs[1], fn: fs[2], hash: fs[3]}
		for _, f := range fs[4:] {
			switch {
			case f == "pp" && !p.pp && !p.stale:
				p.pp = true
			case f == "stale" && !p.stale:
				p.stale = true
			default:
				t.Fatalf("pins.txt:%d: want MODEL SOURCE FUNC HASH [pp] [stale], got %q", n, l)
			}
		}
		ps = append(ps, p)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return ps
}

// ctok is a C token: a word (identifier or number), a string or char literal, a punctuation
// character, or a preprocessor line.
type ctok struct {
	s  string
	pp bool
}

func isWord(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// ctokens splits C source into tokens, dropping comments and whitespace.
func ctokens(src []byte) []ctok {
	var ts []ctok
	bol := true // only whitespace since the line start
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			bol = true
			i++
			continue
		case c == ' ' || c == '\t' || c == '\r' || c == '\f' || c == '\v':
			i++
			continue
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			j := bytes.Index(src[i+2:], []byte("*/"))
			if j < 0 {
				i = len(src)
			} else {
				i += j + 4
			}
			continue
		case c == '#' && bol:
			// a preprocessor line, with continuations; comments inside are dropped
			var b strings.Builder
			for i < len(src) && src[i] != '\n' {
				if src[i] == '\\' && i+1 < len(src) && src[i+1] == '\n' {
					i += 2
					b.WriteByte(' ')
					continue
				}
				if src[i] == '/' && i+1 < len(src) && src[i+1] == '/' {
					for i < len(src) && src[i] != '\n' {
						i++
					}
					break
				}
				if src[i] == '/' && i+1 < len(src) && src[i+1] == '*' {
					j := bytes.Index(src[i+2:], []byte("*/"))
					if j < 0 {
						i = len(src)
					} else {
						i += j + 4
					}
					b.WriteByte(' ')
					continue
				}
				b.WriteByte(src[i])
				i++
			}
			ts = append(ts, ctok{s: strings.Join(strings.Fields(b.String()), " "), pp: true})
			continue
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(src) && src[j] != c && src[j] != '\n' {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			j++
			if j > len(src) {
				j = len(src)
			}
			ts = append(ts, ctok{s: string(src[i:j])})
			i = j
		case isWord(c):
			j := i
			for j < len(src) && isWord(src[j]) {
				j++
			}
			ts = append(ts, ctok{s: string(src[i:j])})
			i = j
		default:
			ts = append(ts, ctok{s: string(c)})
			i++
		}
		bol = false
	}
	return ts
}

// joinTokens is the normalized text: tokens separated by one space only where two words meet,
// preprocessor lines on their own lines.
func joinTokens(ts []string, pp []bool) string {
	var b strings.Builder
	prevWord := false
	for k, s := range ts {
		if pp != nil && pp[k] {
			b.WriteByte('\n')
			b.WriteString(s)
			b.WriteByte('\n')
			prevWord = false
			continue
		}
		w := s != "" && isWord(s[0]) && isWord(s[len(s)-1])
		if w && prevWord {
			b.WriteByte(' ')
		}
		b.WriteString(s)
		prevWord = w
	}
	return b.String()
}

// cFuncs finds the function definitions of a C file at brace depth 0: NAME ( ... ) {, where
// the definition starts after the previous top-level ; or } or preprocessor line. It returns,
// per name, the token ranges of every definition.
func cFuncs(ts []ctok) map[string][][2]int {
	out := map[string][][2]int{}
	depth, start := 0, 0
	// Braces in preprocessor branches: each #elif or #else branch starts at the depth of its
	// #if, and after #endif the depth is the one the first branch left (the branches of a
	// conditional open and close the same braces, as in "#if A ... if (p) { #else if (p) {
	// #endif").
	type cond struct {
		at, first int
		alt       bool
	}
	var conds []cond
	open := "" // the function whose body is being scanned
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		if t.pp {
			d := strings.TrimSpace(strings.TrimPrefix(t.s, "#"))
			switch {
			case strings.HasPrefix(d, "if"):
				conds = append(conds, cond{at: depth})
			case strings.HasPrefix(d, "elif"), strings.HasPrefix(d, "else"):
				if n := len(conds); n > 0 {
					if !conds[n-1].alt {
						conds[n-1].first, conds[n-1].alt = depth, true
					}
					depth = conds[n-1].at
				}
			case strings.HasPrefix(d, "endif"):
				if n := len(conds); n > 0 {
					if conds[n-1].alt {
						depth = conds[n-1].first
					}
					conds = conds[:n-1]
				}
			}
			if depth == 0 {
				start = i + 1
			}
			continue
		}
		switch t.s {
		case "{":
			depth++
		case "}":
			depth--
			if depth == 0 {
				if open != "" {
					rs := out[open]
					rs[len(rs)-1][1] = i + 1
					open = ""
				}
				start = i + 1
			}
		case ";":
			if depth == 0 {
				start = i + 1
			}
		case "(":
			if depth != 0 || open != "" || i == 0 || !isWord(ts[i-1].s[0]) {
				continue
			}
			name := ts[i-1].s
			// match the parameter list
			p, j := 0, i
			for ; j < len(ts); j++ {
				if ts[j].pp {
					continue
				}
				if ts[j].s == "(" {
					p++
				} else if ts[j].s == ")" {
					p--
					if p == 0 {
						break
					}
				}
			}
			// skip attributes after the list: __attribute__((...))
			k := j + 1
			for k < len(ts) && ts[k].s == "__attribute__" {
				q := 0
				k++
				for ; k < len(ts); k++ {
					if ts[k].s == "(" {
						q++
					} else if ts[k].s == ")" {
						q--
						if q == 0 {
							k++
							break
						}
					}
				}
			}
			if k >= len(ts) || ts[k].s != "{" {
				i = j
				continue
			}
			// the body ends where the outer loop comes back to depth 0
			out[name] = append(out[name], [2]int{start, -1})
			open = name
			i = k - 1
			continue
		}
	}
	for name, rs := range out {
		if rs[len(rs)-1][1] < 0 {
			out[name] = rs[:len(rs)-1] // unbalanced to the end of the file
		}
	}
	return out
}

// goFuncs finds the function declarations of a Go file by name (methods by their bare name)
// and returns, per name, the normalized text of each.
func goFuncs(path string) (map[string][]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0) // no comments
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		var buf bytes.Buffer
		if err := printer.Fprint(&buf, fset, fd); err != nil {
			return nil, err
		}
		var s scanner.Scanner
		fs := token.NewFileSet()
		src := buf.Bytes()
		s.Init(fs.AddFile("", fs.Base(), len(src)), src, nil, 0)
		var ts []string
		for {
			_, tok, lit := s.Scan()
			if tok == token.EOF {
				break
			}
			if tok == token.SEMICOLON && lit == "\n" {
				continue // an inserted semicolon is a line break
			}
			if lit == "" {
				lit = tok.String()
			}
			ts = append(ts, lit)
		}
		out[fd.Name.Name] = append(out[fd.Name.Name], joinTokens(ts, nil))
	}
	return out, nil
}

// source is one parsed source file: the normalized text of each function, and for C whether
// its body has preprocessor lines.
type source struct {
	text map[string][]string
	pp   map[string]bool
}

func loadSource(path string) (*source, error) {
	if strings.HasSuffix(path, ".go") {
		m, err := goFuncs(path)
		if err != nil {
			return nil, err
		}
		return &source{text: m, pp: map[string]bool{}}, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	ts := ctokens(b)
	s := &source{text: map[string][]string{}, pp: map[string]bool{}}
	for name, rs := range cFuncs(ts) {
		for _, r := range rs {
			var ss []string
			var pp []bool
			for _, t := range ts[r[0]:r[1]] {
				ss = append(ss, t.s)
				pp = append(pp, t.pp)
				if t.pp {
					s.pp[name] = true
				}
			}
			s.text[name] = append(s.text[name], joinTokens(ss, pp))
		}
	}
	return s, nil
}

func hashText(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}

type sources struct {
	root string
	m    map[string]*source
}

func (ss *sources) get(rel string) (*source, error) {
	if s, ok := ss.m[rel]; ok {
		return s, nil
	}
	s, err := loadSource(filepath.Join(ss.root, rel))
	if err != nil {
		return nil, err
	}
	ss.m[rel] = s
	return s, nil
}

// pinHash is the current hash of a pinned function, or an error when it is missing or defined
// more than once.
func (ss *sources) pinHash(p pin) (hash string, pp bool, err error) {
	s, err := ss.get(p.source)
	if err != nil {
		return "", false, err
	}
	ts := s.text[p.fn]
	switch len(ts) {
	case 0:
		return "", false, fmt.Errorf("%s: no function %s", p.source, p.fn)
	case 1:
		return hashText(ts[0]), s.pp[p.fn], nil
	}
	// One definition per preprocessor branch (a stub for other targets): the hash covers all
	// of them, so a change to any branch is found. The model follows the host branch.
	return hashText(strings.Join(ts, "\n#branch\n")), true, nil
}

func TestPins(t *testing.T) {
	ps := readPins(t)
	if len(ps) == 0 {
		t.Fatal("pins.txt has no pins")
	}
	ss := &sources{root: repoRoot(t), m: map[string]*source{}}
	seen := map[[2]string]bool{}
	var stale []string
	defer func() {
		if len(stale) > 0 {
			t.Logf("%d pins marked stale (changed after their model was checked; review pending): %s", len(stale), strings.Join(stale, ", "))
		}
	}()
	for _, p := range ps {
		k := [2]string{p.model, p.source + " " + p.fn}
		if seen[k] {
			t.Errorf("pins.txt:%d: %s %s is pinned twice for %s", p.line, p.source, p.fn, p.model)
		}
		seen[k] = true
		if _, err := os.Stat(filepath.Join("..", p.model)); err != nil {
			t.Errorf("pins.txt:%d: model %s: %v", p.line, p.model, err)
		}
		h, pp, err := ss.pinHash(p)
		if err != nil {
			t.Errorf("pins.txt:%d: %v", p.line, err)
			continue
		}
		cur := fmt.Sprintf("%s %s %s %s", p.model, p.source, p.fn, h)
		if pp {
			cur += " pp"
		}
		if p.stale {
			stale = append(stale, p.model+" "+p.fn)
		}
		if h != p.hash {
			t.Errorf("pins.txt:%d: %s changed since %s was transcribed. Read the model against the new code and fix the model if it differs. Then replace the line with:\n\t%s\nIf you cannot read the model now, use the line with \" stale\" at the end, and tell the model's owner.", p.line, p.fn, p.model, cur)
		} else if pp != p.pp {
			t.Errorf("pins.txt:%d: the pp mark of %s is wrong; the line must be:\n\t%s", p.line, p.fn, cur)
		}
	}
}

// headerWords is the set of identifiers in a model's header comment: for Go, the comments
// before the import declaration; for Lean, the first /- -/ block.
func headerWords(path string) (map[string]bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s := string(b)
	var h string
	if strings.HasSuffix(path, ".lean") {
		i := strings.Index(s, "/-")
		j := strings.Index(s, "-/")
		if i < 0 || j < i {
			return nil, fmt.Errorf("%s: no header comment", path)
		}
		h = s[i:j]
	} else {
		end := strings.Index(s, "\nimport")
		if end < 0 {
			end = len(s)
		}
		for l := range strings.SplitSeq(s[:end], "\n") {
			if t := strings.TrimSpace(l); strings.HasPrefix(t, "//") {
				h += t + "\n"
			}
		}
	}
	ws := map[string]bool{}
	for _, w := range regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_.]*`).FindAllString(h, -1) {
		ws[strings.TrimRight(w, ".")] = true
	}
	return ws, nil
}

// runtimeFiles lists the transcribable runtime files by base name.
func runtimeFiles(root string) (map[string]string, error) {
	out := map[string]string{}
	for _, dir := range []string{"runtime/core/src", "lib/src/runtime"} {
		es, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			n := e.Name()
			if strings.HasSuffix(n, ".c") || strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
				out[n] = dir + "/" + n
			}
		}
	}
	return out, nil
}

// coverExempt: header words that name a function of a pinned file but are not transcribed.
// Each entry says why.
var coverExempt = map[string]string{
	"model/explore_test.go next":   "the word, not explorer.next (the random choice is free in the model)",
	"model/stw_test.go notetsleep": "abstracted: the timeout is a nondeterministic step",
	"model/stw_test.go startm":     "abstracted: an M without a P is anonymous and always available",
	"model/stw_test.go sysmon":     "abstracted: retake is pinned; sysmon's loop is a free trigger of it",
	"model/gcconc_test.go sysmon":  "abstracted: retake is pinned; sysmon's loop is a free trigger of it",
}

func TestPinsCover(t *testing.T) {
	ps := readPins(t)
	root := repoRoot(t)
	ss := &sources{root: root, m: map[string]*source{}}
	files, err := runtimeFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	byModel := map[string][]pin{}
	for _, p := range ps {
		byModel[p.model] = append(byModel[p.model], p)
	}
	// every model file of this directory, and every Lean file whose header names a runtime file
	models, _ := filepath.Glob("*_test.go")
	var all []string
	for _, m := range models {
		if m != "pins_test.go" {
			all = append(all, "model/"+m)
		}
	}
	leans, _ := filepath.Glob("../lean/*.lean")
	for _, l := range leans {
		all = append(all, "lean/"+filepath.Base(l))
	}
	for _, m := range all {
		ws, err := headerWords(filepath.Join("..", m))
		if err != nil {
			t.Error(err)
			continue
		}
		pinned := map[string]bool{}
		srcs := map[string]bool{}
		for _, p := range byModel[m] {
			pinned[p.source+" "+p.fn] = true
			srcs[p.source] = true
		}
		for w := range ws {
			if rel, ok := files[w]; ok && !srcs[rel] && noPin[m+" "+w] == "" {
				t.Errorf("%s: the header names %s, which has no pin", m, w)
			}
		}
		for src := range srcs {
			s, err := ss.get(src)
			if err != nil {
				t.Error(err)
				continue
			}
			for w := range ws {
				if _, ok := s.text[w]; ok && !pinned[src+" "+w] && coverExempt[m+" "+w] == "" {
					t.Errorf("%s: the header names %s of %s, which is not pinned", m, w, src)
				}
			}
		}
	}
}

// noPin: runtime files a model's header names without transcribing a function of them, as
// "MODEL FILE". Each entry says why.
var noPin = map[string]string{
	"lean/Probe.lean map.go":        "the probe loops are checked by TestProbeShape",
	"lean/SliceGrow.lean string.go": "only the constant maxAlloc, checked by TestSliceGrowTables",
}

// TestProbeShape: every probe loop of map.go starts at i = 1, steps i++ and moves the group by
// g = (g + i) & mask, and nothing else in the loop writes g or i. Then the i-th probe is at
// h + i(i+1)/2 mod 2^k, the sequence of Probe.probe_injective.
func TestProbeShape(t *testing.T) {
	path := filepath.Join(repoRoot(t), "lib/src/runtime/map.go")
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	str := func(n ast.Node) string {
		var b bytes.Buffer
		printer.Fprint(&b, fset, n)
		return b.String()
	}
	isStep := func(a *ast.AssignStmt) bool {
		return len(a.Lhs) == 1 && len(a.Rhs) == 1 && str(a.Lhs[0]) == "g" && strings.HasPrefix(str(a.Rhs[0]), "(g +") && strings.Contains(str(a.Rhs[0]), ".mask")
	}
	// the innermost loop of every probe step
	loopsOf := map[*ast.ForStmt][]*ast.AssignStmt{}
	var stack []ast.Node
	steps := 0
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		if a, ok := n.(*ast.AssignStmt); ok && isStep(a) {
			steps++
			for k := len(stack) - 1; k >= 0; k-- {
				if fs, ok := stack[k].(*ast.ForStmt); ok {
					loopsOf[fs] = append(loopsOf[fs], a)
					break
				}
				if _, ok := stack[k].(*ast.RangeStmt); ok {
					t.Errorf("%s: a probe step in a range loop", fset.Position(a.Pos()))
					break
				}
			}
		}
		return true
	})
	loops, inLoops := len(loopsOf), 0
	for fs, probe := range loopsOf {
		inLoops += len(probe)
		pos := fset.Position(fs.Pos())
		if fs.Init == nil || str(fs.Init) != "i := uintptr(1)" || fs.Cond != nil || fs.Post == nil || str(fs.Post) != "i++" {
			t.Errorf("%s: a probe loop not of the form for i := uintptr(1); ; i++", pos)
		}
		for _, a := range probe {
			if a.Tok != token.ASSIGN || !regexp.MustCompile(`^\(g \+ i\) & [a-z]+\.mask$`).MatchString(str(a.Rhs[0])) {
				t.Errorf("%s: probe step %q, want g = (g + i) & m.mask", fset.Position(a.Pos()), str(a))
			}
		}
		// nothing else writes g or i in the loop body
		ast.Inspect(fs.Body, func(m ast.Node) bool {
			switch x := m.(type) {
			case *ast.AssignStmt:
				for _, l := range x.Lhs {
					if s := str(l); (s == "g" && !slices.Contains(probe, x)) || s == "i" {
						t.Errorf("%s: %s written in a probe loop", fset.Position(x.Pos()), s)
					}
				}
			case *ast.IncDecStmt:
				if s := str(x.X); s == "g" || s == "i" {
					t.Errorf("%s: %s written in a probe loop", fset.Position(x.Pos()), s)
				}
			}
			return true
		})
	}
	if steps != inLoops {
		t.Errorf("map.go: %d probe steps, %d of them in loops", steps, inLoops)
	}
	if loops == 0 {
		t.Error("map.go: no probe loop found")
	}
}

// TestPinsDetect: the hash fires on a changed token and ignores comments and layout; braces in
// preprocessor branches and in strings do not confuse the scan.
func TestPinsDetect(t *testing.T) {
	hash := func(src, fn string) string {
		t.Helper()
		ts := ctokens([]byte(src))
		rs := cFuncs(ts)[fn]
		if len(rs) != 1 {
			t.Fatalf("%s: %d definitions in %q", fn, len(rs), src)
		}
		var ss []string
		var pp []bool
		for _, tk := range ts[rs[0][0]:rs[0][1]] {
			ss = append(ss, tk.s)
			pp = append(pp, tk.pp)
		}
		return hashText(joinTokens(ss, pp))
	}
	base := "static int f(int x) {\n  if (x) {\n    return x + 1;\n  }\n  return 0;\n}\nint g(void) { return 1; }\n"
	h := hash(base, "f")
	for _, same := range []string{
		"static int f(int x) { if (x) { return x+1; } return 0; }\nint g(void) { return 1; }\n",
		"// lead\nstatic int\nf(int x) {\n  /* c { */ if (x) {\n    return x + 1; // }\n  }\n  return 0;\n}\nint g(void) { return 1; }\n",
		"int g(void);\nstatic int f(int x) {\n  if (x) {\n    return x + 1;\n  }\n  return 0;\n}\n",
	} {
		if g := hash(same, "f"); g != h {
			t.Errorf("layout or comment change fired:\n%s", same)
		}
	}
	for _, diff := range []string{
		strings.Replace(base, "x + 1", "x + 2", 1),
		strings.Replace(base, "if (x)", "if (!x)", 1),
		strings.Replace(base, "static int f", "int f", 1),
	} {
		if g := hash(diff, "f"); g == h {
			t.Errorf("a token change did not fire:\n%s", diff)
		}
	}
	// a brace in a string and braces opened in both branches of a conditional
	src := "void a(void) { puts(\"{\"); }\nvoid b(int p) {\n#if T\n  if (p) {\n#else\n  if (p) {\n#endif\n    p++;\n  }\n}\nvoid c(void) { }\n"
	fs := cFuncs(ctokens([]byte(src)))
	for _, n := range []string{"a", "b", "c"} {
		if len(fs[n]) != 1 {
			t.Errorf("%s: %d definitions", n, len(fs[n]))
		}
	}
	ss := &sources{root: t.TempDir(), m: map[string]*source{}}
	if err := os.WriteFile(filepath.Join(ss.root, "x.c"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, pp, err := ss.pinHash(pin{source: "x.c", fn: "b"}); err != nil || !pp {
		t.Errorf("b: pp %v, err %v; want the pp mark", pp, err)
	}
}

// TestSliceGrowTables: the size class tables and constants that lean/SliceGrow.lean transcribes
// are the ones of lib/src/runtime/msize.go and maxalloc.go (64-bit targets: the model does not
// cover wasm, whose maxAlloc is in maxalloc_wasm.go). The pins cover the functions; this test
// covers the data they read, which a pin hash does not see.
func TestSliceGrowTables(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	vals := map[string]string{} // const and var name to its value or element list
	for _, f := range []string{"msize.go", "maxalloc.go"} {
		af, err := parser.ParseFile(fset, filepath.Join(root, "lib/src/runtime", f), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, s := range g.Specs {
				vs, ok := s.(*ast.ValueSpec)
				if !ok || len(vs.Values) != len(vs.Names) {
					continue
				}
				for i, n := range vs.Names {
					var parts []string
					if cl, ok := vs.Values[i].(*ast.CompositeLit); ok {
						for _, e := range cl.Elts {
							parts = append(parts, nodeString(fset, e))
						}
					} else {
						parts = append(parts, nodeString(fset, vs.Values[i]))
					}
					vals[n.Name] = strings.Join(parts, ",")
				}
			}
		}
	}
	// The constants that the Lean model writes as numbers.
	for name, want := range map[string]string{
		"maxSmallSize": "32768", "smallSizeDiv": "8", "smallSizeMax": "1024", "largeSizeDiv": "128",
		"pageSize": "8192", "mallocHeaderSize": "8", "minSizeForMallocHeader": "512", "maxAlloc": "1 << 47",
	} {
		if vals[name] != want {
			t.Errorf("%s = %q, SliceGrow.lean uses %s: read the model against the change", name, vals[name], want)
		}
	}
	lean, err := os.ReadFile(filepath.Join("..", "lean", "SliceGrow.lean"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"classToSize", "sizeToClass8", "sizeToClass128"} {
		m := regexp.MustCompile(`(?s)def ` + name + ` : List Nat := \[(.*?)\]`).FindSubmatch(lean)
		if m == nil {
			t.Errorf("SliceGrow.lean: no def %s", name)
			continue
		}
		got := strings.Join(strings.Fields(strings.ReplaceAll(string(m[1]), ",", " ")), ",")
		if want := vals[name]; got != want {
			t.Errorf("SliceGrow.lean %s differs from msize.go. Copy the table from msize.go and check the proofs again.", name)
		}
	}
}

func nodeString(fset *token.FileSet, n ast.Node) string {
	var b bytes.Buffer
	printer.Fprint(&b, fset, n)
	return b.String()
}
