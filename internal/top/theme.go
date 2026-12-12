package top

// rgb is a 24-bit colour, 0xRRGGBB. Bubble Tea lowers it to 256 or 16
// colours on a terminal without truecolor.
type rgb uint32

// keepBG as the background of a style leaves the background of the cell.
const keepBG rgb = 0xff000000

// The palette: dark ink surfaces, a violet accent, and one colour per
// goroutine state.
const (
	cInk      rgb = 0x15141c
	cPanel    rgb = 0x19181f
	cCard     rgb = 0x1c1b26
	cLine     rgb = 0x2b2939
	cLineSoft rgb = 0x24222f
	cText     rgb = 0xebe8f7
	cSub      rgb = 0xb0abc8
	cMuted    rgb = 0x7d7896
	cFaint    rgb = 0x4f4b63
	cGreen    rgb = 0x5fd8a3
	cAmber    rgb = 0xf3b75c
	cRed      rgb = 0xff6b81
	cBlue     rgb = 0x74b4ff
	cAccent   rgb = 0x7c6cff
	cAccentHi rgb = 0xa89cff
	cAccentLo rgb = 0x342d6b
	cPink     rgb = 0xf08bd0
	cSel      rgb = 0x2c2656
	cHover    rgb = 0x211f2e
	cBand     rgb = 0x1f1c30
)

var catColor = [nCats]rgb{
	catNone:     cFaint,
	catRunning:  0x5fd8a3,
	catRunnable: 0xf3b75c,
	catSyscall:  0xf08bd0,
	catChan:     0x74b4ff,
	catSync:     0xff6b81,
	catSleep:    0x6f6a8a,
	catGC:       0xff9f5a,
	catIO:       0x5fd0d8,
	catWait:     0x8a82b8,
}

func (c rgb) parts() (uint8, uint8, uint8) { return uint8(c >> 16), uint8(c >> 8), uint8(c) }

// lerp mixes a into b by t in [0, 1].
func lerp(a, b rgb, t float64) rgb {
	t = min(max(t, 0), 1)
	ar, ag, ab := a.parts()
	br, bg, bb := b.parts()
	m := func(x, y uint8) rgb { return rgb(float64(x) + (float64(y)-float64(x))*t + 0.5) }
	return m(ar, br)<<16 | m(ag, bg)<<8 | m(ab, bb)
}

// dim fades c toward the ink, for what lies outside the window.
func dim(c rgb) rgb { return lerp(c, cInk, 0.62) }
