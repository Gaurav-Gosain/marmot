package codegen

import (
	"go/parser"
	"go/token"
	"maps"
	"slices"
	"strings"
	"testing"
)

// TestCompatPushesListed checks that compatPushes names exactly the
// symbols runtime/linkname_reflect.go, runtime/linkname_compat.go, reflect/linkname_compat.go and math/big/arith_marmot.go push: a push missing from the set
// is emitted in every program (and changes -release binaries), a name in
// the set that the file does not push is a stale entry.
func TestCompatPushesListed(t *testing.T) {
	var pushed []string
	for _, path := range []string{"../../lib/src/runtime/linkname_reflect.go", "../../lib/src/runtime/linkname_compat.go", "../../lib/src/reflect/linkname_compat.go", "../../lib/src/math/big/arith_marmot.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				if fs := strings.Fields(c.Text); len(fs) == 3 && fs[0] == "//go:linkname" {
					pushed = append(pushed, fs[2])
				}
			}
		}
	}
	slices.Sort(pushed)
	listed := slices.Sorted(maps.Keys(compatPushes))
	if !slices.Equal(pushed, listed) {
		t.Errorf("linkname_reflect.go pushes %v; compatPushes lists %v", pushed, listed)
	}
}
