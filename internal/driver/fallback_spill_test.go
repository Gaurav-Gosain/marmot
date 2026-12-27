package driver

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// Inspect the cache before the driver can report warnings. A sibling
// worker can fail here, or a different build can already be reading it.
func TestFallbackSpill(t *testing.T) {
	t.Setenv("MARMOT_PASSCHECK", "escape")
	t.Setenv("MARMOT_PASSCHECK_STRICT", "0")
	for _, tc := range []struct {
		name, reject string
		split        int
	}{
		{"ordinary", "", 0},
		{"ordinary-split", "", 1},
		{"single", "fb.B", 0},
		{"instances", "fb.B", 0},
		{"users", "fb.helper", 0},
		{"later-part", "fb.B", 1},
		{"first-part", "fb.A", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MARMOT_TEST_PASSCHECK_REJECT", tc.reject)
			fs := token.NewFileSet()
			f, err := parser.ParseFile(fs, "fb.go", `package fb
func A(n int) int { return n+1 }
func B(n int) int { return n+2 }
func helper(n int) int { return n+3 }`, 0)
			if err != nil {
				t.Fatal(err)
			}
			files := []*ast.File{f}
			pkg, _, err := ssautil.BuildPackage(&types.Config{}, fs, types.NewPackage("fb", "fb"), files, ssa.SanityCheckFunctions)
			if err != nil {
				t.Fatal(err)
			}
			rt := pkg.Prog.CreatePackage(types.NewPackage("runtime", "runtime"), nil, nil, true)
			cg, err := codegen.NewProgram(pkg.Prog, []*ssa.Package{rt, pkg}, map[*types.Package][]*ast.File{pkg.Pkg: files}, codegen.Options{GOOS: "linux", GOARCH: "amd64", Separate: true})
			if err != nil {
				t.Fatal(err)
			}
			b := build{cfg: Config{Root: t.TempDir(), Emit: "obj"}, work: t.TempDir()}
			keys := []string{"fb"}
			var failed atomic.Bool
			var mods []codegen.Module
			if tc.name == "instances" || tc.name == "users" {
				mods, _, err = cg.GenerateInstanceParts(pkg, tc.name == "users")
				if len(mods) != 1 {
					t.Fatalf("the rejected split left %d modules", len(mods))
				}
			} else {
				mods, err = cg.GenerateParts(pkg, tc.split, func(i int, m *codegen.Module) error {
					return b.spillPart(0, i, m, true, &failed, keys, 1)
				})
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.split > 0 && len(mods) < 2 {
				t.Fatal("package did not split")
			}
			if err := b.spillParts(0, &mods[0], mods[1:], true, &failed, keys, 1); err != nil {
				t.Fatal(err)
			}
			fallback := tc.reject != ""
			if got := cg.Fallbacks(); (len(got) > 0) != fallback {
				t.Fatalf("unexpected fallbacks: %v", got)
			}
			if paths, _, _, ok := b.cachedParts(keys[0]); ok == fallback {
				t.Errorf("cache hit %v for reject %q: %v", ok, tc.reject, paths)
			}
			if fallback && filepath.Dir(mods[0].Path) != b.work {
				t.Error("published the package header")
			}
			if tc.name == "later-part" {
				// A and B are separate parts in member order.
				if _, ok := b.cachedModule(partKey(keys[0], b.escSum(0), 1)); ok || b.partKeys[0] != "" {
					t.Error("published the rejected part or its backend key")
				}
			}
		})
	}
}

func TestFallbackWarningDedup(t *testing.T) {
	shared := codegen.Fallback{Pkg: "a", Func: "shared", Checker: "escape", What: "stack"}
	other := shared
	other.Pkg = "b"
	var log strings.Builder
	reportFallbacks(&log, []codegen.Fallback{shared, {Pkg: "a", Func: "unrelated"}, other})
	if strings.Count(log.String(), shared.Message()) != 1 || !strings.Contains(log.String(), "unrelated") {
		t.Fatalf("expected one warning per decision: %s", log.String())
	}
}
