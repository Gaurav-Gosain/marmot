package top

import (
	"strconv"
	"unicode/utf8"
)

type attr uint8

const (
	aBold attr = 1 << iota
	aFaint
)

// style is how a cell draws. A background of keepBG keeps the cell's.
type style struct {
	fg, bg rgb
	a      attr
}

func fg(c rgb) style            { return style{fg: c, bg: keepBG} }
func (s style) bold() style     { s.a |= aBold; return s }
func (s style) on(bg rgb) style { s.bg = bg; return s }

// canvas is the screen as flat columns with one entry per cell. The view
// draws into it and encodes it once per frame. A frame reuses the columns
// of the one before, so drawing allocates nothing per cell, and the mouse
// handler hits the same cells the eye sees.
type canvas struct {
	w, h int
	ch   []rune
	fg   []rgb
	bg   []rgb
	at   []attr
	out  []byte
}

// reset clears the canvas to w by h cells of background bg.
func (c *canvas) reset(w, h int, bg rgb) {
	w, h = max(w, 0), max(h, 0)
	n := w * h
	if cap(c.ch) < n {
		c.ch, c.fg, c.bg, c.at = make([]rune, n), make([]rgb, n), make([]rgb, n), make([]attr, n)
	}
	c.w, c.h = w, h
	c.ch, c.fg, c.bg, c.at = c.ch[:n], c.fg[:n], c.bg[:n], c.at[:n]
	for i := range n {
		c.ch[i], c.fg[i], c.bg[i], c.at[i] = ' ', cText, bg, 0
	}
}

func (c *canvas) set(x, y int, r rune, s style) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	i := y*c.w + x
	c.ch[i], c.fg[i], c.at[i] = r, s.fg, s.a
	if s.bg != keepBG {
		c.bg[i] = s.bg
	}
}

// fill clears a rectangle to background bg.
func (c *canvas) fill(x, y, w, h int, bg rgb) {
	for j := max(y, 0); j < min(y+h, c.h); j++ {
		for i := max(x, 0); i < min(x+w, c.w); i++ {
			k := j*c.w + i
			c.ch[k], c.fg[k], c.bg[k], c.at[k] = ' ', cText, bg, 0
		}
	}
}

// tint sets only the background of a rectangle.
func (c *canvas) tint(x, y, w, h int, bg rgb) {
	for j := max(y, 0); j < min(y+h, c.h); j++ {
		for i := max(x, 0); i < min(x+w, c.w); i++ {
			c.bg[j*c.w+i] = bg
		}
	}
}

// narrow maps r to a rune one cell wide: a wide rune or a control
// character would shift the cells after it.
func narrow(r rune) rune {
	switch {
	case r < 0x20:
		return ' '
	case r < 0x1100, r >= 0x2000 && r < 0x2c00:
		return r
	}
	return '?'
}

// text draws s from x on row y, at most maxw cells, with an ellipsis when
// it cuts. It returns the cells it used.
func (c *canvas) text(x, y int, s string, st style, maxw int) int {
	if maxw <= 0 || y < 0 || y >= c.h {
		return 0
	}
	cut := utf8.RuneCountInString(s) > maxw
	i := 0
	for _, r := range s {
		if i == maxw {
			break
		}
		if cut && i == maxw-1 {
			r = '…'
		}
		c.set(x+i, y, narrow(r), st)
		i++
	}
	return i
}

// textR draws s so that it ends just before column right.
func (c *canvas) textR(right, y int, s string, st style) int {
	n := utf8.RuneCountInString(s)
	return c.text(right-n, y, s, st, n)
}

// hline draws w copies of r from x on row y.
func (c *canvas) hline(x, y, w int, r rune, s style) {
	for i := range w {
		c.set(x+i, y, r, s)
	}
}

// ansi encodes the canvas with truecolor SGR codes where the style
// changes. A blank cell shows only its background, so it keeps the
// foreground of the run it is in.
func (c *canvas) ansi() []byte {
	b := c.out[:0]
	for y := range c.h {
		if y > 0 {
			b = append(b, "\x1b[m\n"...)
		}
		have := false
		var cf, cb rgb
		var ca attr
		for x := range c.w {
			i := y*c.w + x
			r, f, bg, a := c.ch[i], c.fg[i], c.bg[i], c.at[i]
			if r == ' ' && have {
				f, a = cf, ca
			}
			if !have || f != cf || bg != cb || a != ca {
				b = sgr(b, f, bg, a)
				cf, cb, ca, have = f, bg, a, true
			}
			b = utf8.AppendRune(b, r)
		}
	}
	b = append(b, "\x1b[m"...)
	c.out = b
	return b
}

func sgr(b []byte, f, bg rgb, a attr) []byte {
	b = append(b, "\x1b[0"...)
	if a&aBold != 0 {
		b = append(b, ";1"...)
	}
	if a&aFaint != 0 {
		b = append(b, ";2"...)
	}
	b = appendColor(b, ";38;2;", f)
	b = appendColor(b, ";48;2;", bg)
	return append(b, 'm')
}

func appendColor(b []byte, prefix string, c rgb) []byte {
	r, g, bl := c.parts()
	b = append(b, prefix...)
	b = strconv.AppendUint(b, uint64(r), 10)
	b = append(b, ';')
	b = strconv.AppendUint(b, uint64(g), 10)
	b = append(b, ';')
	return strconv.AppendUint(b, uint64(bl), 10)
}

// plain encodes the canvas as text with no colour and no trailing blanks.
func (c *canvas) plain() []byte {
	b := c.out[:0]
	for y := range c.h {
		if y > 0 {
			b = append(b, '\n')
		}
		row := c.ch[y*c.w : (y+1)*c.w]
		end := len(row)
		for end > 0 && row[end-1] == ' ' {
			end--
		}
		for _, r := range row[:end] {
			b = utf8.AppendRune(b, r)
		}
	}
	c.out = b
	return b
}
