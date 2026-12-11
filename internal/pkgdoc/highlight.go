package pkgdoc

import (
	"bytes"
	"fmt"
	"go/scanner"
	"go/token"
	"html"
	"strings"
)

// identFunc says what an identifier links to. i counts the identifiers
// from 0 in source order, off is the byte offset. It returns the link and
// a CSS class, both possibly empty.
type identFunc func(i, off int, name string) (href, class string)

// highlight returns src as HTML with token classes and links. With lines
// set, each line is a span with an id L1, L2, ... and a line number link.
func highlight(src []byte, ident identFunc, lines bool) string {
	return highlightLang(src, ident, lines, false)
}

// highlightMgo returns .mgo source as HTML: Go plus the forms that .mgo
// adds. enum and match, kernel before func and shared before var are
// keywords, and so is the ? that ends a call. go for needs nothing: go and
// for are Go keywords.
func highlightMgo(src []byte) string {
	return highlightLang(src, mgoIdent(src), false, true)
}

// mgoIdent marks the words that .mgo adds to Go as keywords.
func mgoIdent(src []byte) identFunc {
	return func(_, off int, name string) (string, string) {
		next := func(word string) bool {
			rest := bytes.TrimLeft(src[off+len(name):], " \t")
			return bytes.HasPrefix(rest, []byte(word)) && (len(rest) == len(word) || !isIdentByte(rest[len(word)]))
		}
		switch {
		case name == "enum" || name == "match",
			name == "kernel" && next("func"),
			name == "shared" && next("var"):
			return "", "k"
		}
		return "", ""
	}
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func highlightLang(src []byte, ident identFunc, lines, mgo bool) string {
	h := &hl{lines: lines}
	h.open()
	fset := token.NewFileSet()
	file := fset.AddFile("", -1, len(src))
	var s scanner.Scanner
	s.Init(file, src, func(token.Position, string) {}, scanner.ScanComments)
	last, n := 0, 0
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.SEMICOLON && lit != ";" {
			continue // an inserted semicolon
		}
		off := file.Offset(pos)
		text := lit
		if text == "" {
			text = tok.String()
		}
		end := off + len(text)
		if end > len(src) || off < last {
			continue
		}
		h.emit(string(src[last:off]), "", "")
		raw := string(src[off:end])
		switch {
		case tok == token.IDENT:
			href, class := "", ""
			if ident != nil {
				href, class = ident(n, off, raw)
			}
			n++
			h.emit(raw, class, href)
		case tok.IsKeyword():
			h.emit(raw, "k", "")
		case tok == token.STRING || tok == token.CHAR:
			h.emit(raw, "s", "")
		case tok == token.INT || tok == token.FLOAT || tok == token.IMAG:
			h.emit(raw, "m", "")
		case tok == token.COMMENT:
			h.emit(raw, "c", "")
		case mgo && tok == token.ILLEGAL && raw == "?":
			h.emit(raw, "k", "")
		default:
			h.emit(raw, "", "")
		}
		last = end
	}
	h.emit(string(src[last:]), "", "")
	h.close()
	return h.b.String()
}

type hl struct {
	b     strings.Builder
	lines bool
	line  int
}

func (h *hl) open() {
	if !h.lines {
		return
	}
	h.line++
	fmt.Fprintf(&h.b, `<span class="l" id="L%d"><a class="ln" href="#L%d" aria-hidden="true" tabindex="-1" data-n="%d"></a>`, h.line, h.line, h.line)
}

func (h *hl) close() {
	if h.lines {
		h.b.WriteString("</span>")
	}
}

// emit writes text with an optional class and link. Text that spans lines
// is split so every line span stays well formed.
func (h *hl) emit(text, class, href string) {
	for {
		seg, rest, nl := strings.Cut(text, "\n")
		if seg != "" {
			h.piece(seg, class, href)
		}
		if !nl {
			return
		}
		if h.lines {
			// Each line is a block, so no newline goes between them.
			h.close()
			h.open()
		} else {
			h.b.WriteString("\n")
		}
		text = rest
	}
}

func (h *hl) piece(text, class, href string) {
	esc := html.EscapeString(text)
	switch {
	case href != "":
		if class != "" {
			fmt.Fprintf(&h.b, `<a href="%s" class="%s">%s</a>`, html.EscapeString(href), class, esc)
		} else {
			fmt.Fprintf(&h.b, `<a href="%s">%s</a>`, html.EscapeString(href), esc)
		}
	case class != "":
		fmt.Fprintf(&h.b, `<span class="%s">%s</span>`, class, esc)
	default:
		h.b.WriteString(esc)
	}
}
