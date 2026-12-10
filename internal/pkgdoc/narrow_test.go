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

// TestHomeWidth lays the index page out in Chromium at 390, 1280 and 1920
// px. The index has no contents list and no rail. On a wide window its
// column must sit in the middle and the package list must take two columns.
// Before, the column stayed at the left edge and the right half of the
// window was empty. At every width, each row shows the synopsis under the
// path, a path or a module heading breaks only after a slash, and the page does not scroll
// sideways. The site gets one more package with a long path, so that the
// path must break on a phone. The result is "" or names what is wrong.
func TestHomeWidth(t *testing.T) {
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
	const expr = `(() => {
		const w = window.innerWidth, bad = [];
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
		if (document.documentElement.scrollWidth > w) bad.push("scrolls sideways");
		if (w >= 1200) {
			const gap = Math.abs(r.left - (w - r.right));
			const cols = new Set(rows.map(e => Math.round(e.getBoundingClientRect().left))).size;
			if (gap > 1) bad.push("left " + r.left + " px, right " + (w - r.right) + " px");
			if (r.width < 0.6 * w) bad.push("width " + r.width + " px of " + w);
			if (cols !== 2) bad.push(cols + " columns");
		}
		return [...new Set(bad)].join(", ");
	})()`
	for _, w := range []string{"390", "1280", "1920"} {
		cmd := exec.Command(node, harness, out, "-page", "index.html", "-width", w, "-result", expr)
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
			t.Fatalf("index.html at %s px: %v %v\n%s\n%s", w, err, jerr, b, stderr.String())
		}
		if len(r.Exceptions) > 0 || r.Error != "" {
			t.Errorf("index.html at %s px: %v %s", w, r.Exceptions, r.Error)
		}
		if *r.Result != "" {
			t.Errorf("index.html at %s px: %s", w, *r.Result)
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
