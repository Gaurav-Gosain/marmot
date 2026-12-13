package playfs

import (
	"slices"
	"testing"
)

// The playground offers the host packages a program can build with its standard packages:
// vec, linalg and cpu everywhere, and web and its graphics bindings in a program for a web
// page. web/fetch, workers and workers/d1 need net/http.
func TestHostPackages(t *testing.T) {
	for _, c := range []struct {
		web       bool
		want, not []string
	}{
		{true, []string{"web", "web/webgl", "web/wgpu", "vec", "linalg", "cpu", "internal/hostcall"}, []string{"web/fetch", "workers", "workers/d1"}},
		{false, []string{"vec", "linalg", "cpu"}, []string{"web", "web/webgl", "web/wgpu", "internal/hostcall", "web/fetch", "workers", "workers/d1"}},
	} {
		got, err := HostPackages("../../..", c.web)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range c.want {
			if !slices.Contains(got, p) {
				t.Errorf("web %v: HostPackages misses %s: %v", c.web, p, got)
			}
		}
		for _, p := range c.not {
			if slices.Contains(got, p) {
				t.Errorf("web %v: HostPackages holds %s: %v", c.web, p, got)
			}
		}
	}
}
