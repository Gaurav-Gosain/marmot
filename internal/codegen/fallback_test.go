package codegen

import "testing"

func TestSharedFallbackPackages(t *testing.T) {
	p := new(Program)
	for _, pkg := range []string{"b", "a"} {
		_, err := p.withFallback(func(safe map[string]family) (Module, error) {
			if safe["shared"] == 0 {
				return Module{}, &fallbackErr{reqs: []fallbackReq{{sym: "shared", fam: famStack, fb: Fallback{Func: "shared", Checker: "escape", What: "stack"}}}}
			}
			return Module{Name: pkg}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := p.Fallbacks(); len(got) != 2 || got[0].Pkg != "a" || got[1].Pkg != "b" {
		t.Fatalf("expected a fallback in both packages, got %v", got)
	}
}
