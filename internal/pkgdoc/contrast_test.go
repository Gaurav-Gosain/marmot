package pkgdoc

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestPaletteContrast checks the palette of doc.css in both themes: every
// text color must reach WCAG AA (4.5:1) on every ground it can sit on, and
// the two copies of the dark palette (the media query and data-theme) must
// be the same.
func TestPaletteContrast(t *testing.T) {
	css, err := assets.ReadFile("assets/doc.css")
	if err != nil {
		t.Fatal(err)
	}
	src := string(css)
	block := func(start string) map[string]string {
		i := strings.Index(src, start)
		if i < 0 {
			t.Fatalf("doc.css has no %q block", start)
		}
		body := src[i+len(start):]
		body = body[:strings.Index(body, "}")]
		vars := map[string]string{}
		for _, m := range regexp.MustCompile(`(--[\w-]+):\s*([^;]+);`).FindAllStringSubmatch(body, -1) {
			vars[m[1]] = strings.TrimSpace(m[2])
		}
		return vars
	}
	light := block(":root {")
	dark := block(`:root[data-theme="dark"] {`)
	media := block(`:root:not([data-theme="light"]) {`)
	if fmt.Sprint(dark) != fmt.Sprint(media) {
		t.Errorf("the two dark palettes differ:\n%v\n%v", dark, media)
	}
	for name, theme := range map[string]map[string]string{"light": light, "dark": dark} {
		get := func(v string) string {
			if c, ok := theme[v]; ok {
				return c
			}
			return light[v] // a dark theme inherits what it does not set
		}
		texts := []string{"--text", "--text-2", "--muted", "--accent", "--danger", "--c-kw", "--c-str", "--c-num", "--c-com", "--c-def", "--c-text"}
		grounds := []string{"--bg", "--bg-subtle", "--fill", "--code-bg"}
		for _, fg := range texts {
			for _, bg := range grounds {
				check(t, name, fg, get(fg), bg, get(bg))
			}
		}
		// The Run button: page-colored text on the accent.
		check(t, name, "--bg", get("--bg"), "--accent", get("--accent"))
	}
}

func check(t *testing.T, theme, fgName, fg, bgName, bg string) {
	t.Helper()
	a, b := luminance(t, fg), luminance(t, bg)
	r := (math.Max(a, b) + 0.05) / (math.Min(a, b) + 0.05)
	if r < 4.5 {
		t.Errorf("%s: %s %s on %s %s has contrast %.2f, want at least 4.5", theme, fgName, fg, bgName, bg, r)
	}
}

func luminance(t *testing.T, hex string) float64 {
	t.Helper()
	if len(hex) != 7 || hex[0] != '#' {
		t.Fatalf("color %q is not #rrggbb", hex)
	}
	var l float64
	for i, w := range []float64{0.2126, 0.7152, 0.0722} {
		v, err := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		if err != nil {
			t.Fatal(err)
		}
		c := float64(v) / 255
		if c <= 0.03928 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		l += w * c
	}
	return l
}
