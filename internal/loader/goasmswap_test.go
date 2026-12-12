package loader

import "testing"

func TestGoasmFallbackTags(t *testing.T) {
	for _, c := range []struct{ env, today, asm string }{
		{"GOFLAGS=-buildvcs=false -tags=marmot,purego,noasm,x -mod=mod", "-buildvcs=false -tags=marmot,purego,noasm,x -mod=mod", "-buildvcs=false -tags=marmot,x -mod=mod"},
		{"GOFLAGS=-tags=math_big_pure_go", "-tags=math_big_pure_go", "-tags="},
		{"GOFLAGS=-tags=marmot", "-tags=marmot", "-tags=marmot"},
	} {
		today, asm := asmFlags([]string{"HOME=/h", c.env})
		if today != c.today || asm != c.asm {
			t.Errorf("asmFlags(%q) = %q, %q; want %q, %q", c.env, today, asm, c.today, c.asm)
		}
	}
}
