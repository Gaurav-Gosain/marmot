package ssacheck

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

func TestStaticLoadLocalWrite(t *testing.T) {
	pkg := buildSSA(t, `package p
var X = 1
var Y = X
func write() { X = 2 }
`)
	initFn := pkg.Func("init")
	uses := IndexGlobalUses([]*ssa.Function{initFn, pkg.Func("write")})
	var loads []*ssa.UnOp
	for _, u := range uses.uses[pkg.Members["X"].(*ssa.Global)] {
		if ld, ok := u.in.(*ssa.UnOp); ok {
			loads = append(loads, ld)
		}
	}
	if n, bad := StaticLoads(initFn, loads, uses, nil); n != 1 || len(bad) != 1 || !strings.Contains(bad[0], "stored twice") {
		t.Fatalf("expected rejection for a second package-local store, checked %d, got %v", n, bad)
	}
}
