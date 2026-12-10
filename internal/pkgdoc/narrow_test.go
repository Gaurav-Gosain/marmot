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
