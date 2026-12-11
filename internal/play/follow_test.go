package play

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestFollowCursor runs the page (static/) in headless Chromium against canned replies and
// checks how a source line selects its stage lines (testdata/follow_check.js):
//
//   - the pointer lights nothing, over source lines, line numbers and stage lines;
//   - the cursor selects its line while it moves over 200 lines, one line a frame. The 95th
//     percentile frame stays under 50 ms and the slowest under 200 ms, and the stage does not
//     scroll;
//   - Esc clears the selection;
//   - a click on a line number selects the line and the badge counts its blocks. n jumps to
//     the next block and scrolls the stage. A click on a stage line selects its source line;
//   - with Follow cursor off, the cursor selects nothing.
//
// Before, a hover lit the line and scrolled the stage to it. Skipped without node or Chromium
// (CHROMIUM names it, default chromium).
func TestFollowCursor(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the page in Chromium")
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
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("static")); err != nil {
		t.Fatal(err)
	}
	check, err := os.ReadFile("testdata/follow_check.js")
	if err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	index = bytes.Replace(index, []byte("<script src=\"play.js\"></script>"), []byte("<script src=\"play.js\"></script>\n<script src=\"follow_check.js\"></script>"), 1)

	// a source of 400 lines; lines 10 to 390 each give two blocks of 6 stage rows, one in each
	// half of a stage of about 4600 rows
	var srcText strings.Builder
	srcText.WriteString("package main\n\nfunc main() {\n")
	for i := 4; i <= 399; i++ {
		fmt.Fprintf(&srcText, "\tx%d := %d\n", i, i)
	}
	srcText.WriteString("}\n")
	var text []string
	var lines []int
	for half := 0; half < 2; half++ {
		for n := 10; n <= 390; n++ {
			for k := 0; k < 6; k++ {
				text = append(text, fmt.Sprintf("  %%v%d.%d = add i64 %%a, %d ; half %d", n, k, n, half))
				lines = append(lines, n)
			}
		}
	}
	compile := map[string]any{
		"ok": true, "millis": 1,
		"stages": map[string]any{"mlir": map[string]any{"text": strings.Join(text, "\n"), "lines": lines}},
	}
	initial := map[string]any{"modes": []string{"dev"}, "stages": []string{"mlir"}, "source": srcText.String()}
	files := map[string]any{"compile": compile, "api/initial": initial}
	for name, v := range files {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, b := range map[string][]byte{"index.html": index, "follow_check.js": check} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cmd := exec.Command(node, harness, dir, "-page", "index.html", "-result", "followCheck()", "-timeout", "45000")
	cmd.Env = append(os.Environ(), "CHROMIUM="+chromium)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if strings.Contains(stderr.String(), "memory available") {
		t.Skip(strings.TrimSpace(stderr.String()))
	}
	var r struct {
		Result *struct {
			Fail  []string
			Stats string
		}
		Exceptions []string
		Error      string
	}
	if jerr := json.Unmarshal(b, &r); jerr != nil || r.Result == nil {
		t.Fatalf("%v %v\n%s\n%s", err, jerr, b, stderr.String())
	}
	if len(r.Exceptions) > 0 || r.Error != "" {
		t.Errorf("%v %s", r.Exceptions, r.Error)
	}
	for _, f := range r.Result.Fail {
		t.Error(f)
	}
	t.Logf("cursor over 200 lines: %s", r.Result.Stats)
}
