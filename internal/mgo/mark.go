package mgo

import (
	"go/scanner"
	"go/token"
	"sort"
)

// tryMarker replaces a postfix ?: a selector binds like a postfix operator,
// so call?.mgoTry_() keeps the precedence of the call.
const tryMarker = ".mgoTry_()"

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
	prev := token.ILLEGAL
	for i, t := range toks {
		if t.tok == token.COMMENT {
			continue
		}
		if t.tok == token.ILLEGAL && t.lit == "?" {
			if prev != token.RPAREN {
				errs = append(errs, m.errAt(t.off, CodeTryCall, "? applies only to a call whose last result is an error"))
			}
			if next := nextTok(toks, i); next != nil {
				switch next.tok {
				case token.SEMICOLON, token.RBRACE, token.EOF,
					// inside a larger expression: lower.go reports M0400.
					token.RPAREN, token.RBRACK, token.COMMA, token.COLON:
				default:
					errs = append(errs, m.errAt(next.off, CodeAfterTry, "nothing may follow ? yet"))
				}
			}
			edits = append(edits, segment{oStart: t.off, oLen: 1})
			repl = append(repl, tryMarker)
		}
		prev = t.tok
	}
	if len(errs) > 0 {
		return nil, errs
	}
	m.build(edits, repl)
	return m, nil
}

type tok struct {
	off int
	tok token.Token
	lit string
}

// nextTok is the first token after toks[i] that is not a comment.
func nextTok(toks []tok, i int) *tok {
	for j := i + 1; j < len(toks); j++ {
		if toks[j].tok != token.COMMENT {
			return &toks[j]
		}
	}
	return nil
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
