package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A results file with no results is unreadable for the generator: a page from it would read
// "0 of 0 conformance tests pass".
func TestLoadNoResults(t *testing.T) {
	dir := t.TempDir()
	for _, text := range []string{"{}", "{\"git\":\"abc\",\"results\":[]}", "not json"} {
		p := filepath.Join(dir, "r.json")
		os.WriteFile(p, []byte(text), 0o644)
		if r := load(p); r != nil {
			t.Errorf("load(%q) = %+v, want nil", text, r)
		}
	}
	p := filepath.Join(dir, "r.json")
	os.WriteFile(p, []byte("{\"git\":\"abc\",\"results\":[{\"name\":\"run/core/a\",\"status\":\"pass\"}]}"), 0o644)
	if r := load(p); r == nil || len(r.Results) != 1 {
		t.Errorf("load of one result = %+v", r)
	}
}
