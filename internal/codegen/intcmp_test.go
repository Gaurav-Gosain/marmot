package codegen

import (
	"go/constant"
	"go/token"
	"go/types"
	"os"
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

// The front end reads both switches once at startup. Only an exact 0
// disables either switch, independently of the other one.
func TestComparisonSwitches(t *testing.T) {
	for _, tc := range []struct {
		integer, str     string
		wantInt, wantStr bool
	}{
		{"", "", true, true},
		{"0", "1", false, true},
		{"1", "0", true, false},
		{"0extra", "0extra", true, true},
	} {
		for name, value := range map[string]string{
			"MARMOT_TIER0_INTCMP":   tc.integer,
			"MARMOT_TIER0_STRINGEQ": tc.str,
		} {
			t.Setenv(name, value)
			if value == "" {
				if err := os.Unsetenv(name); err != nil {
					t.Fatal(err)
				}
			}
		}
		if i, s := comparisonSwitches(); i != tc.wantInt || s != tc.wantStr {
			t.Errorf("INTCMP=%q STRINGEQ=%q gave %v, %v. Expected %v, %v.", tc.integer, tc.str, i, s, tc.wantInt, tc.wantStr)
		}
	}
}
