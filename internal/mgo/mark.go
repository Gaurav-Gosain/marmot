package mgo

import (
	"go/scanner"
	"go/token"
	"sort"
	"strconv"
)

// Pass 1 markers. enum and match are contextual keywords: they start a
// construct only where no Go statement or declaration can start with an
// identifier, so a .go file that uses them as names keeps its meaning.
//
// tryMarker replaces a postfix ?: a selector binds like a postfix operator,
// so call?.mgoTry_() keeps the precedence of the call.
const tryMarker = ".mgoTry_()"

// goForMarker replaces the go of a go for statement: the loop becomes a
// for statement with this label, which lower.go finds.
const goForMarker = "mgoGoFor_:"

// segment is one replaced region: mLen bytes at mStart of the marked text
// stand for oLen bytes at oStart of the original.
type segment struct{ mStart, mLen, oStart, oLen int }

// marked is a .mgo file after pass 1: text go/parser accepts, and the map
// back to the original bytes.
type marked struct {
	name string
	src  []byte // the original .mgo text
	text []byte // the marked text
	segs []segment
	file *token.File // positions of the original
	// commas are the offsets of the commas between enum variants.
	commas []int
	// cimport is set when a string starts with c:, which a C header
	// import does (cimport.go).
	cimport bool
	// kernels are the offsets of the func keywords of kernel funcs.
	kernels []int
	// gpu is set when the file imports package gpu.
	gpu bool
}

// mark runs pass 1 over a .mgo file.
func mark(name string, src []byte) (*marked, ErrorList) {
	m := &marked{name: name, src: src}
	m.file = token.NewFileSet().AddFile(name, -1, len(src))
	var s scanner.Scanner
	s.Init(m.file, src, func(token.Position, string) {}, scanner.ScanComments)
	var toks []tok
	for {
		pos, t, lit := s.Scan()
		toks = append(toks, tok{m.file.Offset(pos), t, lit})
		if t == token.EOF {
			break
		}
	}
	var errs ErrorList
	var edits []segment // in original offsets; mStart unused until built
	var repl []string
	add := func(off, n int, s string) {
		edits = append(edits, segment{oStart: off, oLen: n})
		repl = append(repl, s)
	}
	// code holds the indices of the tokens that are not comments.
	var code []int
	for i, t := range toks {
		if t.tok != token.COMMENT {
			code = append(code, i)
		}
	}
	at := func(k int) tok {
		if k < 0 || k >= len(code) {
			return tok{off: len(src), tok: token.EOF}
		}
		return toks[code[k]]
	}
	depth := 0
	for k := 0; k < len(code); k++ {
		t := at(k)
		switch t.tok {
		case token.LBRACE:
			depth++
		case token.RBRACE:
			depth--
		case token.STRING:
			if len(t.lit) > 3 && t.lit[1:3] == "c:" {
				m.cimport = true
			}
			if t.lit == strconv.Quote(GPUPath) {
				m.gpu = true // gpu.Launch of a kernel lowers to its typed Launch
			}
		case token.ILLEGAL:
			if t.lit != "?" {
				break
			}
			if at(k-1).tok != token.RPAREN {
				errs = append(errs, m.errAt(t.off, CodeTryCall, "? applies only to a call whose last result is an error"))
			}
			switch at(k + 1).tok {
			case token.SEMICOLON, token.RBRACE, token.EOF,
				// inside a larger expression: lower.go reports M0400.
				token.RPAREN, token.RBRACK, token.COMMA, token.COLON:
			default:
				errs = append(errs, m.errAt(at(k+1).off, CodeAfterTry, "nothing may follow ? yet"))
			}
			add(t.off, 1, tryMarker)
		case token.GO:
			// go for: a go statement needs a call, so no Go statement
			// starts with these two tokens. The marker labels the loop.
			if depth > 0 && isStmtStart(at(k-1).tok) && at(k+1).tok == token.FOR {
				add(t.off, len("go"), goForMarker)
			}
		case token.IDENT:
			switch {
			case t.lit == "enum" && depth == 0 && (k == 0 || at(k-1).tok == token.SEMICOLON) &&
				at(k+1).tok == token.IDENT && (at(k+2).tok == token.LBRACE || at(k+2).tok == token.LBRACK):
				end, e := markEnum(m, at, k, add)
				errs = append(errs, e...)
				k = end // the closing brace: depth is unchanged
			case t.lit == "kernel" && depth == 0 && (k == 0 || at(k-1).tok == token.SEMICOLON) && at(k+1).tok == token.FUNC:
				// kernel func: an identifier cannot come before func at the
				// top level of a Go file.
				add(t.off, len("kernel"), "")
				m.kernels = append(m.kernels, at(k+1).off)
			case t.lit == "shared" && depth > 0 && isStmtStart(at(k-1).tok) && at(k+1).tok == token.VAR:
				// shared var: a statement cannot start with an identifier
				// followed by var. The marker labels the declaration.
				add(t.off, len("shared"), sharedMarker)
			case t.lit == "match" && depth > 0 && isStmtStart(at(k-1).tok):
				if open := matchOpen(at, k); open > 0 {
					// The brace after a subject such as T{1} or a func literal
					// opens the subject, not the body: the body's closing brace
					// ends the statement.
					if c := at(closeOf(at, open) + 1).tok; c != token.SEMICOLON && c != token.RBRACE && c != token.EOF {
						errs = append(errs, m.errAt(t.off, CodeMatchParen, "put the match subject in parentheses: it contains {"))
						break
					}
					add(t.off, len("match"), "switch mgoMatch_(")
					add(at(open).off, 0, ")")
				}
			}
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	sortEdits(edits, repl)
	m.build(edits, repl)
	return m, nil
}

type tok struct {
	off int
	tok token.Token
	lit string
}

// sortEdits sorts the pass 1 edits by offset, keeping the order of edits
// at the same offset, with their replacements.
func sortEdits(edits []segment, repl []string) {
	idx := make([]int, len(edits))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return edits[idx[a]].oStart < edits[idx[b]].oStart })
	e2 := make([]segment, len(edits))
	r2 := make([]string, len(edits))
	for i, j := range idx {
		e2[i], r2[i] = edits[j], repl[j]
	}
	copy(edits, e2)
	copy(repl, r2)
}

// isStmtStart reports whether a token before an identifier puts the
// identifier at the start of a statement.
func isStmtStart(t token.Token) bool {
	return t == token.SEMICOLON || t == token.LBRACE || t == token.COLON
}

// matchOpen returns the index of the brace that opens the body of a match
// statement whose keyword is token k, or -1 when the tokens after the
// identifier match continue a Go statement (match(x), match.f, match = 1,
// match := 1, match[i], match <- v, match:, match++). A subject in
// parentheses is a match only when a brace follows it.
func matchOpen(at func(int) tok, k int) int {
	switch at(k + 1).tok {
	case token.IDENT, token.INT, token.FLOAT, token.IMAG, token.CHAR, token.STRING,
		token.MUL, token.AND, token.SUB, token.ADD, token.NOT, token.XOR, token.LPAREN,
		token.FUNC: // a func literal subject: M0406 asks for parentheses
	default:
		return -1
	}
	depth := 0
	for j := k + 1; ; j++ {
		switch at(j).tok {
		case token.LPAREN, token.LBRACK:
			depth++
		case token.RPAREN, token.RBRACK:
			depth--
			if depth == 0 && at(k+1).tok == token.LPAREN && j == closeOf(at, k+1) && at(j+1).tok != token.LBRACE {
				return -1 // match(x) is a call
			}
		case token.LBRACE:
			if depth == 0 {
				return j
			}
		case token.SEMICOLON, token.EOF, token.RBRACE:
			if depth == 0 {
				return -1
			}
		}
		if at(j).tok == token.EOF {
			return -1
		}
	}
}

// closeOf returns the index of the bracket that closes the one at k.
func closeOf(at func(int) tok, k int) int {
	depth := 0
	for j := k; ; j++ {
		switch at(j).tok {
		case token.LPAREN, token.LBRACK, token.LBRACE:
			depth++
		case token.RPAREN, token.RBRACK, token.RBRACE:
			if depth--; depth == 0 {
				return j
			}
		case token.EOF:
			return j
		}
	}
}

// markEnum marks the enum declaration whose keyword is token k:
//
//	enum N[P] { A, B{X int} }  =>  type N[P] struct { mgoEnum_ struct{}; A struct{}; B struct{X int} }
//
// The lowering (enum.go) reads the variants back from this struct.
//
// It returns the index of the closing brace.
func markEnum(m *marked, at func(int) tok, k int, add func(off, n int, s string)) (int, ErrorList) {
	add(at(k).off, len("enum"), "type")
	j := k + 2
	if at(j).tok == token.LBRACK {
		j = closeOf(at, j) + 1
	}
	if at(j).tok != token.LBRACE {
		return j, ErrorList{m.errAt(at(j).off, CodeEnumDecl, "expected { after the enum name")}
	}
	add(at(j).off, 0, "struct ")
	add(at(j).off+1, 0, " mgoEnum_ struct{};")
	for j++; ; {
		switch t := at(j); t.tok {
		case token.RBRACE:
			return j, nil
		case token.SEMICOLON:
			j++
		case token.IDENT:
			if at(j+1).tok == token.LBRACE {
				add(at(j+1).off, 0, " struct")
				j = closeOf(at, j+1) + 1
			} else {
				add(t.off+len(t.lit), 0, " struct{}")
				j++
			}
			switch at(j).tok {
			case token.COMMA:
				add(at(j).off, 1, ";")
				m.commas = append(m.commas, at(j).off)
				j++
			case token.SEMICOLON, token.RBRACE:
			default:
				return j, ErrorList{m.errAt(at(j).off, CodeEnumDecl, "expected a comma or a new line after an enum variant")}
			}
		default:
			return j, ErrorList{m.errAt(t.off, CodeEnumDecl, "expected an enum variant name")}
		}
	}
}

// build makes the marked text from edits (sorted, in original offsets).
func (m *marked) build(edits []segment, repl []string) {
	out := make([]byte, 0, len(m.src)+len(edits)*len(tryMarker))
	last := 0
	for i, e := range edits {
		out = append(out, m.src[last:e.oStart]...)
		e.mStart, e.mLen = len(out), len(repl[i])
		out = append(out, repl[i]...)
		m.segs = append(m.segs, e)
		last = e.oStart + e.oLen
	}
	m.text = append(out, m.src[last:]...)
}

// orig maps an offset of the marked text to the original. An offset inside
// a replaced region maps to the start of the construct.
func (m *marked) orig(off int) int {
	i := sort.Search(len(m.segs), func(i int) bool { return m.segs[i].mStart > off }) - 1
	if i < 0 {
		return off
	}
	s := m.segs[i]
	if off < s.mStart+s.mLen {
		return s.oStart
	}
	return s.oStart + s.oLen + off - s.mStart - s.mLen
}

// inMarker reports whether the marked offset is inside a replaced region.
func (m *marked) inMarker(off int) bool {
	i := sort.Search(len(m.segs), func(i int) bool { return m.segs[i].mStart > off }) - 1
	return i >= 0 && off < m.segs[i].mStart+m.segs[i].mLen
}

// pos is the line and column of an original offset.
func (m *marked) pos(off int) (line, col int) {
	p := m.file.Position(m.file.Pos(off))
	return p.Line, p.Column
}

func (m *marked) errAt(off int, code, msg string) Error {
	l, c := m.pos(off)
	return Error{File: m.name, Line: l, Col: c, Code: code, Msg: msg}
}
