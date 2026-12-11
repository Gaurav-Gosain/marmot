package pkgdoc

import (
	"strings"
	"testing"
)

// TestHighlightMgo checks that each form .mgo adds to Go gets the keyword
// class, and that the same words stay plain where they are names, in
// comments and in strings.
func TestHighlightMgo(t *testing.T) {
	src := "enum Shape {\n\tCircle{R float64}\n}\n" +
		"kernel func f(t gpu.Thread) {\n\tshared var part [64]float32\n\tgo for i := range n {\n\t}\n}\n" +
		"func g(s Shape) error {\n\tdata := os.ReadFile(p)?\n\tmatch s {\n\t}\n" +
		"\tkernel := 1 // enum? shared var\n\tshared = \"c:zlib.h?x\"\n\treturn nil\n}\n"
	got := highlightMgo([]byte(src))
	for _, want := range []string{
		`<span class="k">enum</span> Shape`,
		`<span class="k">kernel</span> <span class="k">func</span>`,
		`<span class="k">shared</span> <span class="k">var</span>`,
		`<span class="k">go</span> <span class="k">for</span>`,
		`(p)<span class="k">?</span>`,
		`<span class="k">match</span> s`,
		"\tkernel := <span class=\"m\">1</span>",
		`<span class="c">// enum? shared var</span>`,
		"\tshared = <span class=\"s\">&#34;c:zlib.h?x&#34;</span>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %s\n%s", want, got)
		}
	}
	// Go source keeps ? plain: it is not a Go token.
	if g := highlight([]byte("a?b"), nil, false); strings.Contains(g, `class="k"`) {
		t.Errorf("Go source marks ?: %s", g)
	}
}
