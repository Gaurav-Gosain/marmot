package mgolsp

import (
	"net/url"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// pos is an LSP position: a line and a column in UTF-16 code units.
type pos struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type rng struct {
	Start pos `json:"start"`
	End   pos `json:"end"`
}

// offset converts an LSP position to a byte offset of text.
func offset(text []byte, p pos) int {
	off := 0
	for l := 0; l < p.Line; l++ {
		i := indexByte(text[off:], '\n')
		if i < 0 {
			return len(text)
		}
		off += i + 1
	}
	for c := 0; c < p.Character && off < len(text) && text[off] != '\n'; {
		r, n := utf8.DecodeRune(text[off:])
		off += n
		c += utf16Len(r)
	}
	return off
}

// position converts a byte offset of text to an LSP position.
func position(text []byte, off int) pos {
	off = min(max(off, 0), len(text))
	var p pos
	start := 0
	for i := 0; i < off; i++ {
		if text[i] == '\n' {
			p.Line++
			start = i + 1
		}
	}
	for i := start; i < off; {
		r, n := utf8.DecodeRune(text[i:])
		i += n
		p.Character += utf16Len(r)
	}
	return p
}

func utf16Len(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

// uriPath returns the file path of a file URI, or "".
func uriPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	return filepath.FromSlash(u.Path)
}

func pathURI(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

func isMgo(path string) bool { return strings.HasSuffix(path, ".mgo") }
