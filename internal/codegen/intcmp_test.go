package codegen

import (
	"go/constant"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
)

func TestIntegerSelfComparison(t *testing.T) {
	old := optIntCmp
	defer func() { optIntCmp = old }()
	for _, tc := range []struct {
		arch     string
		on, same bool
		kind     types.BasicKind
		op       token.Token
		want     string
	}{
		{"amd64", true, true, types.Uint32, token.EQL, "constant(true)"},
		{"amd64", true, true, types.Int, token.NEQ, "constant(false)"},
		{"amd64", true, true, types.Float64, token.NEQ, "llvm.fcmp"},
		{"amd64", true, false, types.Int, token.NEQ, "llvm.icmp"},
		{"amd64", false, true, types.Int, token.EQL, "llvm.icmp"},
		{"arm64", true, true, types.Int, token.EQL, "llvm.icmp"},
	} {
		optIntCmp = tc.on
		typ := types.Typ[tc.kind]
		x := ssa.NewConst(constant.MakeInt64(1), typ)
		y := ssa.NewConst(constant.MakeInt64(1), typ)
		f := &funcGen{m: &moduleGen{p: &Program{opts: Options{GOARCH: tc.arch}}},
			tm: newTypeMapper(types.SizesFor("gc", tc.arch)), vals: map[ssa.Value]string{x: "%x", y: "%y"}}
		f.b = &f.body
		if tc.same {
			y = x
		}
		f.binop(tc.op, x, y, typ, nil)
		if got := f.b.String(); !strings.Contains(got, tc.want) || strings.Contains(tc.want, "constant") && strings.Contains(got, "icmp") {
			t.Errorf("%+v emitted %s", tc, got)
		}
	}
}
