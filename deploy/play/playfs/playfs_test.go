package playfs

import (
	"slices"
	"testing"
)

// The playground offers the host packages a web page program can build with its standard
// packages: vec, linalg, cpu, web and its graphics bindings; web/fetch and workers need
// net/http.
func TestHostPackages(t *testing.T) {
	got, err := HostPackages("../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"web", "web/webgl", "web/wgpu", "vec", "linalg", "cpu", "internal/hostcall"} {
		if !slices.Contains(got, p) {
			t.Errorf("HostPackages misses %s: %v", p, got)
		}
	}
	for _, p := range []string{"web/fetch", "workers"} {
		if slices.Contains(got, p) {
			t.Errorf("HostPackages holds %s, which imports net/http: %v", p, got)
		}
	}
}
