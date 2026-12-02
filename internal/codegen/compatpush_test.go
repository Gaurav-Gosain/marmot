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
// symbols runtime/linkname_reflect.go pushes: a push missing from the set
// is emitted in every program (and changes -release binaries), a name in
// the set that the file does not push is a stale entry.
func TestCompatPushesListed(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "../../lib/src/runtime/linkname_reflect.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var pushed []string
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if fs := strings.Fields(c.Text); len(fs) == 3 && fs[0] == "//go:linkname" {
				pushed = append(pushed, fs[2])
			}
		}
	}
	slices.Sort(pushed)
	listed := slices.Sorted(maps.Keys(compatPushes))
	if !slices.Equal(pushed, listed) {
		t.Errorf("linkname_reflect.go pushes %v; compatPushes lists %v", pushed, listed)
	}
}
