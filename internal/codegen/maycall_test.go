package codegen

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The write barrier caches reset at every op that may call. A go dialect op calls unless it
// is in goNoCall, so every op the frontend emits is either listed there or resets them.
func TestMayCall(t *testing.T) {
	for _, c := range []struct {
		text string
		want bool
	}{
		{"llvm.call @runtime.chanrecv1(%s)", true},
		{"go.chan_recv %s : %s", true},
		{"go.chan_send %s, %s : %s", true},
		{"go.new %s, %s", true},
		{"go.make_slice %s", true},
		{"go.map_update %s", true},
		{"go.iface_call %s", true},
		{"go.index %s[%s] len %s", false},
		{"go.slice %s[%s] cap %s", false},
		{"go.nil_check %s", false},
		{"llvm.store %s, %s", false},
		{"llvm.load %s", false},
	} {
		if got := mayCall(c.text); got != c.want {
			t.Errorf("mayCall(%q) = %v, want %v", c.text, got, c.want)
		}
	}
	// Every op in goNoCall is one the frontend emits: a stale entry would hide a renamed op.
	files, _ := filepath.Glob("*.go")
	emitted := map[string]bool{}
	re := regexp.MustCompile(`"go\.([a-z_]+)`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			emitted[m[1]] = true
		}
	}
	if len(emitted) < 10 {
		t.Fatalf("found %d go ops in the sources", len(emitted))
	}
	for op := range goNoCall {
		if !emitted[op] {
			t.Errorf("goNoCall lists go.%s, which the frontend does not emit", op)
		}
	}
}
