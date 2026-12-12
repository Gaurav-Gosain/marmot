package top

// wordFont is a bitmap font six units high. The header draws two units
// per cell with half blocks, so a letter is three rows tall.
var wordFont = map[rune][6]string{
	'a': {"....", ".##.", "...#", ".###", "#..#", ".###"},
	'm': {".....", "####.", "#.#.#", "#.#.#", "#.#.#", "#.#.#"},
	'o': {"....", ".##.", "#..#", "#..#", "#..#", ".##."},
	'r': {"....", "#.##", "##..", "#...", "#...", "#..."},
	't': {".#.", "###", ".#.", ".#.", ".#.", ".##"},
}

// wordmarkWidth is the width of the drawn word in cells.
func wordmarkWidth(word string) int {
	w := 0
	for _, r := range word {
		if g, ok := wordFont[r]; ok {
			if w > 0 {
				w++
			}
			w += len(g[0])
		}
	}
	return w
}

// drawWordmark draws word three rows tall from x, y, violet into pink
// from left to right, and returns its width.
func drawWordmark(c *canvas, x, y int, word string) int {
	total := wordmarkWidth(word)
	cx := x
	for _, r := range word {
		g, ok := wordFont[r]
		if !ok {
			continue
		}
		if cx > x {
			cx++
		}
		for gx := range len(g[0]) {
			t := float64(cx+gx-x) / float64(max(total-1, 1))
			col := style{fg: lerp(cAccent, cPink, t*t), bg: keepBG}
			for row := range 3 {
				top, bot := g[2*row][gx] == '#', g[2*row+1][gx] == '#'
				switch {
				case top && bot:
					c.set(cx+gx, y+row, '█', col)
				case top:
					c.set(cx+gx, y+row, '▀', col)
				case bot:
					c.set(cx+gx, y+row, '▄', col)
				}
			}
		}
		cx += len(g[0])
	}
	return cx - x
}
