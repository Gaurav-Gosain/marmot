package main

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"strings"
	"testing"
)

func TestLabelPrograms(t *testing.T) {
	const mixed = `package main
import "fmt"

func pair() (int,int) {return 1,2}
func main(){
	fmt.Println(pair())
	fmt.Printf("%d\n",3)
	fmt.Print(4," ")
	fmt.Println()
	println(5)
	print(6," ")
	println()
}
`
	set := token.NewFileSet()
	cfg := gotypes.Config{Importer: importer.ForCompiler(set, "source", nil)}
	for _, src := range []string{mixed, program(4251)} {
		for _, stream := range []string{"stdout", "stderr"} {
			copy, ambiguous := labelPrints(src, stream)
			again, _ := labelPrints(copy, stream)
			if strings.Count(copy, "\n") != strings.Count(src, "\n") || strings.Contains(src, "__fuzz") || again != copy {
				t.Fatalf("changed lines or repeated markers for %s", stream)
			}
			seen := map[string]bool{}
			for _, label := range marker.FindAllString(copy, -1) {
				label = strings.TrimSpace(label)
				if seen[label] {
					t.Errorf("duplicate label %q", label)
				}
				seen[label] = true
			}
			if src == mixed && (!ambiguous || len(seen) != map[string]int{"stdout": 4, "stderr": 3}[stream]) {
				t.Fatalf("missing %s labels:\n%s", stream, copy)
			}
			file, err := parser.ParseFile(set, "p.go", copy, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := cfg.Check("main", set, []*ast.File{file}, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestRaceAccessOrder(t *testing.T) {
	report := func(a, b string) string {
		return "==================\nWARNING: DATA RACE\nWrite at 0x1:\n  main." + a + "()\n\nPrevious read at 0x2:\n  main." + b + "()\n==================\n"
	}
	a := stderrDiff(report("a", "b"), report("c", "d"))
	b := stderrDiff(report("b", "a"), report("d", "c"))
	if !a.sameFailure(b) || a.sameFailure(stderrDiff(report("a", "b"), report("c", "e"))) {
		t.Fatalf("race stderr comparison lost the access pair: %+v %+v", a.id, b.id)
	}
}

func TestMapLabel(t *testing.T) {
	const prefix = "__fuzz123key__ "
	a := stderrDiff(prefix+"1 0", prefix+"1 123")
	if !a.sameFailure(stderrDiff(prefix+"1 42", prefix+"1 99")) || a.sameFailure(stderrDiff(prefix+"2 0", prefix+"2 123")) {
		t.Fatalf("expected just the key to be stable: %+v", a.id)
	}
}
