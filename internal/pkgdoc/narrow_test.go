package pkgdoc

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNarrowPages lays pages of a generated site out in headless Chromium at
// phone widths and at a desktop width, through the browser harness of
// tests/wasm/js, and fails when a page is wider than the window: on a phone
// that page scrolls sideways and hides part of the top bar. A code block may
// scroll inside its own box. The site has a long title, as marmot doc -title
// gives one for a module and the standard library. Skipped without node or
// Chromium (CHROMIUM names it, default chromium).
func TestNarrowPages(t *testing.T) {
	if testing.Short() {
		t.Skip("lays pages out in Chromium")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	chromium := os.Getenv("CHROMIUM")
	if chromium == "" {
		chromium = "chromium"
	}
	if _, err := exec.LookPath(chromium); err != nil {
		t.Skipf("no Chromium (%s): set CHROMIUM", chromium)
	}
	harness, err := filepath.Abs("../../tests/wasm/js/harness.mjs")
	if err != nil {
		t.Fatal(err)
	}
	out := genSite(t, "marmot packages and the Go standard library, a title longer than a phone is wide")
	pages := []string{"index.html", "example.com/demo/index.html", "example.com/demo/src/demo.go.html"}
	for _, w := range []string{"320", "390", "1440"} {
		for _, p := range pages {
			cmd := exec.Command(node, harness, out, "-page", p, "-width", w, "-result", "document.documentElement.scrollWidth - window.innerWidth")
			cmd.Env = append(os.Environ(), "CHROMIUM="+chromium)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			b, err := cmd.Output()
			if strings.Contains(stderr.String(), "memory available") {
				t.Skip(strings.TrimSpace(stderr.String()))
			}
			var r struct {
				Result     *float64
				Exceptions []string
				Error      string
			}
			if jerr := json.Unmarshal(b, &r); jerr != nil || r.Result == nil {
				t.Fatalf("%s at %s px: %v %v\n%s\n%s", p, w, err, jerr, b, stderr.String())
			}
			if len(r.Exceptions) > 0 || r.Error != "" {
				t.Errorf("%s at %s px: %v %s", p, w, r.Exceptions, r.Error)
			}
			if *r.Result > 0 {
				t.Errorf("%s at %s px: the page is %v px wider than the window", p, w, *r.Result)
			}
		}
	}
}

// TestLayout lays the three page types of a site out in Chromium: the
// index, a package page and a source page, at 390, 1280, 1920 and 2560 px.
// No page may scroll sideways. On a window 1200 px or wider, the main
// column must sit in the middle of the space it has: the gap between the
// column and the contents list (or the window edge) must equal the gap
// between the column and the rail (or the other edge), within 2 px. When
// the page has a contents list and a rail, the space outside them must be
// the same on both sides too. Before, the column of a package page stayed
// next to the contents list, with about 540 px empty before the rail at
// 1920 px.
//
// The index page has more checks. Its package list takes two columns on a
// wide window and fills its column, each row shows the synopsis under the path, and a path or a
// module heading breaks only after a slash. The site gets one more package
// with a long path, so that the path must break on a phone. On the package
// page, the Constants and Variables lines of the Index name what they
// link to. The result is "" or names what is wrong.
func TestLayout(t *testing.T) {
	if testing.Short() {
		t.Skip("lays pages out in Chromium")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	chromium := os.Getenv("CHROMIUM")
	if chromium == "" {
		chromium = "chromium"
	}
	if _, err := exec.LookPath(chromium); err != nil {
		t.Skipf("no Chromium (%s): set CHROMIUM", chromium)
	}
	harness, err := filepath.Abs("../../tests/wasm/js/harness.mjs")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.Abs("testdata/demo")
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOPROXY=off")
	pkgs, err := Load(LoadConfig{Dir: dir, Patterns: []string{"./..."}, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	// A second load gives a package of its own to rename. Package holds a
	// sync.Once, so it is not copied.
	more, err := Load(LoadConfig{Dir: dir, Patterns: []string{"./sub"}, Env: env})
	if err != nil || len(more) != 1 {
		t.Fatalf("load ./sub: %d packages, %v", len(more), err)
	}
	long := more[0]
	long.Path = long.Module + "/averyveryverylongpathelement/anotherlongpathelementname/yetanotherlongelement"
	pkgs = append(pkgs, long)
	out := t.TempDir()
	if err := Generate(pkgs, Options{Out: out, Title: "marmot packages and the Go standard library"}); err != nil {
		t.Fatal(err)
	}
	// balance is shared by every page: col selects the main column.
	const balance = `const balance = (col, bad) => {
		const cw = document.documentElement.clientWidth;
		if (document.documentElement.scrollWidth > cw) bad.push("scrolls sideways");
		if (cw < 1200) return;
		const shown = (s) => { const e = document.querySelector(s); if (!e || getComputedStyle(e).display === "none") return null; const r = e.getBoundingClientRect(); return r.width > 0 ? r : null; };
		const c = shown(col);
		if (!c) { bad.push("no " + col); return; }
		const side = shown(".side"), rail = shown(".rail");
		const l = c.left - (side ? side.right : 0), r = (rail ? rail.left : cw) - c.right;
		if (Math.abs(l - r) > 2) bad.push("column gaps " + Math.round(l) + " px left, " + Math.round(r) + " px right");
		if (side && rail && Math.abs(side.left - (cw - rail.right)) > 2) bad.push("outside " + Math.round(side.left) + " px left, " + Math.round(cw - rail.right) + " px right");
	};`
	const home = `(() => {
		const w = window.innerWidth, bad = [];
		` + balance + `
		balance(".pkglist", bad);
		const list = document.querySelector(".pkglist");
		const r = list.getBoundingClientRect();
		const rows = [...list.querySelectorAll("tr")];
		if (!rows.some(tr => tr.querySelector("a").textContent.includes("yetanotherlongelement"))) bad.push("no long path");
		for (const a of [...list.querySelectorAll("td:first-child a"), ...document.querySelectorAll(".home h2")]) {
			const tw = document.createTreeWalker(a, NodeFilter.SHOW_TEXT);
			for (let n; (n = tw.nextNode()); ) {
				if (!n.data.trim()) continue;
				const g = document.createRange();
				g.selectNodeContents(n);
				if (g.getClientRects().length > 1) bad.push("path element " + JSON.stringify(n.data) + " breaks inside");
			}
		}
		for (const tr of rows) {
			const [p, s] = tr.children;
			if (s.getBoundingClientRect().top < p.getBoundingClientRect().bottom - 1) bad.push("synopsis beside its path");
		}
		if (w >= 1200) {
			const cols = new Set(rows.map(e => Math.round(e.getBoundingClientRect().left))).size;
			// the list fills its column: 60% of the window, or 72rem
			// (1152 px) where the column stops at 80rem
			if (r.width < Math.min(0.6 * w, 1152)) bad.push("width " + r.width + " px of " + w);
			if (cols !== 2) bad.push(cols + " columns");
		}
		return [...new Set(bad)].join(", ");
	})()`
	const pkg = `(() => {
		const bad = [];
		` + balance + `
		balance("main > .pkg-head", bad);
		const idx = document.querySelector("#pkg-index .index").textContent;
		if (!idx.includes("const MaxSide")) bad.push("the Index does not name constant MaxSide");
		if (!idx.includes("var ErrTooBig")) bad.push("the Index does not name variable ErrTooBig");
		return [...new Set(bad)].join(", ");
	})()`
	const src = `(() => {
		const bad = [];
		` + balance + `
		balance("main > pre.source", bad);
		return [...new Set(bad)].join(", ");
	})()`
	for _, w := range []string{"390", "1280", "1920", "2560"} {
		for _, c := range []struct{ page, expr string }{
			{"index.html", home},
			{"example.com/demo/index.html", pkg},
			{"example.com/demo/src/demo.go.html", src},
		} {
			cmd := exec.Command(node, harness, out, "-page", c.page, "-width", w, "-result", c.expr)
			cmd.Env = append(os.Environ(), "CHROMIUM="+chromium)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			b, err := cmd.Output()
			if strings.Contains(stderr.String(), "memory available") {
				t.Skip(strings.TrimSpace(stderr.String()))
			}
			var r struct {
				Result     *string
				Exceptions []string
				Error      string
			}
			if jerr := json.Unmarshal(b, &r); jerr != nil || r.Result == nil {
				t.Fatalf("%s at %s px: %v %v\n%s\n%s", c.page, w, err, jerr, b, stderr.String())
			}
			if len(r.Exceptions) > 0 || r.Error != "" {
				t.Errorf("%s at %s px: %v %s", c.page, w, r.Exceptions, r.Error)
			}
			if *r.Result != "" {
				t.Errorf("%s at %s px: %s", c.page, w, *r.Result)
			}
		}
	}
}

// TestRelPath checks the paths of the home page: relative to the module
// heading, whole for the standard library, with a <wbr> after each slash.
func TestRelPath(t *testing.T) {
	for _, c := range []struct{ mod, p, want string }{
		{"github.com/x/m", "github.com/x/m/web/fetch", "web/fetch"},
		{"github.com/x/m", "github.com/x/m", "m"},
		{"github.com/x/m", "github.com/x/mother", "github.com/x/mother"},
		{"std", "archive/tar", "archive/tar"},
	} {
		if got := relPath(c.mod, c.p); got != c.want {
			t.Errorf("relPath(%q, %q) = %q, want %q", c.mod, c.p, got, c.want)
		}
	}
	if got := slashWbr("a/<b>/c"); got != `<span class="seg">a/</span><wbr><span class="seg">&lt;b&gt;/</span><wbr><span class="seg">c</span>` {
		t.Errorf("slashWbr = %q", got)
	}
}
