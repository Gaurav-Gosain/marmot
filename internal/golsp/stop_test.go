package golsp

import (
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// TestExitStopsBackgroundWork checks that a session runs no work after
// Serve returns: an edit schedules a whole-package check 2 s later, and an
// exit before then must cancel it. Work that a session leaves behind
// changes what the next session or test sees.
func TestExitStopsBackgroundWork(t *testing.T) {
	env := testEnv(t)
	src := func(n int) string { return "package a\n\nfunc F() int { return " + string(rune('0'+n)) + " }\n" }
	dir := writeTree(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n",
		"a/a.go": src(1),
	})
	var runs, after atomic.Int64
	var returned atomic.Bool
	worker := func(req CheckRequest) (CheckResult, error) {
		runs.Add(1)
		if returned.Load() {
			after.Add(1)
		}
		return RunCheck(req)
	}
	c := startServerWith(t, Config{Env: env, Worker: worker})
	c.call("initialize", map[string]any{"rootUri": pathURI(dir), "capabilities": map[string]any{}})
	aFile := filepath.Join(dir, "a", "a.go")
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": pathURI(aFile), "languageId": "go", "version": 1, "text": src(1)}})
	c.waitDiags(aFile, func(ds []map[string]any) bool { return len(ds) == 0 })
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": pathURI(aFile), "version": 2},
		"contentChanges": []any{map[string]any{"text": src(2)}}})
	c.call("textDocument/hover", map[string]any{"textDocument": map[string]any{"uri": pathURI(aFile)}, "position": find(t, src(2), "F", 0, 0)})
	c.stop(t)
	returned.Store(true)
	time.Sleep(3 * time.Second)
	if n := after.Load(); n != 0 {
		t.Errorf("%d whole-package checks started after Serve returned (%d in all)", n, runs.Load())
	}
}
