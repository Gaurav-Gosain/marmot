package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestRuntimeGODEBUGKeys keeps testdata/runtime_godebug.txt equal to the
// runtime GODEBUG keys of the installed gc, so a key that a new gc adds
// shows up as a failure here instead of as a setting marmot ignores
// without a trace. A key marked honored must appear in the runtime sources.
func TestRuntimeGODEBUGKeys(t *testing.T) {
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Skip("no go command")
	}
	src, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "src", "runtime", "runtime1.go"))
	if err != nil {
		t.Skip(err)
	}
	body := string(src)
	i := strings.Index(body, "var dbgvars = ")
	if i < 0 {
		t.Fatal("runtime1.go has no dbgvars")
	}
	body = body[i:]
	body = body[:strings.Index(body, "\n}\n")]
	var gc []string
	for _, m := range regexp.MustCompile(`\{name: "([a-z0-9]+)"`).FindAllStringSubmatch(body, -1) {
		gc = append(gc, m[1])
	}
	slices.Sort(gc)

	golden, err := os.ReadFile("testdata/runtime_godebug.txt")
	if err != nil {
		t.Fatal(err)
	}
	var have []string
	status := map[string]string{}
	for line := range strings.SplitSeq(string(golden), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, s, ok := strings.Cut(line, "\t")
		if !ok || (s != "honored" && s != "ignored") {
			t.Fatalf("testdata/runtime_godebug.txt: bad line %q", line)
		}
		have = append(have, k)
		status[k] = s
	}
	for _, k := range gc {
		if _, ok := status[k]; !ok {
			t.Errorf("gc has the runtime GODEBUG key %s: add it to testdata/runtime_godebug.txt (honored or ignored)", k)
		}
	}
	for _, k := range have {
		if !slices.Contains(gc, k) {
			t.Errorf("gc no longer has the runtime GODEBUG key %s: remove it from testdata/runtime_godebug.txt", k)
		}
	}

	var rt strings.Builder
	for _, dir := range []string{"../../lib/src/runtime", "../../runtime/core/src"} {
		files, _ := filepath.Glob(filepath.Join(dir, "*"))
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, _ := os.ReadFile(f)
			rt.Write(b)
		}
	}
	for k, s := range status {
		if s == "honored" && !strings.Contains(rt.String(), `"`+k) {
			t.Errorf("%s is marked honored, but the runtime sources do not name it", k)
		}
	}
}
