package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"strings"
	"testing"
)

func TestReduceFields(t *testing.T) {
	const src = `package main

import "math"

func dead() float64 { return dead() }
type point struct{ X, Y int }
func read(arg point, unused int) int { return arg.X + 25 }
func main() {
	x := math.Sin(3)
	y := x + 4
	_ = y
	println(read(point{3, 9}, 42), read(point{X: 5, Y: 6}, 12))
}
`
	keep := func(s string) bool {
		return strings.Count(s, "read(point{") == 2 && strings.Contains(s, "return arg.X")
	}
	got, note := shrink(t.Context(), src, "", 100, keep)
	if note != "" || !keep(got) {
		t.Fatalf("lost failure: %s\n%s", note, got)
	}
	for _, part := range []string{"import", "dead", "unused", "Y", "+", "42", "12"} {
		if strings.Contains(got, part) {
			t.Errorf("kept %q:\n%s", part, got)
		}
	}
	if !strings.Contains(got, "read(point{0})") || !strings.Contains(got, "read(point{X: 0})") {
		t.Errorf("did not reduce both literals:\n%s", got)
	}
}

func TestReduceLoop(t *testing.T) {
	const src = `package main
func main() {
	for i := 0; i < 99; i++ {
		println(i)
	}
}
`
	for _, loop := range []bool{true, false} {
		keep := func(s string) bool {
			return strings.Contains(s, "println(i)") && (!loop || strings.Contains(s, "i < "))
		}
		got, note := shrink(t.Context(), src, "", 50, keep)
		if note != "" || !keep(got) || strings.Contains(got, "99") || strings.Contains(got, "for ") != loop || (!loop && strings.Count(got, "{") != 1) {
			t.Errorf("keep loop %v: %s\n%s", loop, note, got)
		}
	}
}

// Deleting either print yields the same source. Deleting the definition
// leaves unresolved names. Neither should cost a second external check.
func TestReduceCandidates(t *testing.T) {
	const src = "package main\n\nfunc main() {\n\tx := 12\n\tprintln(x)\n\tprintln(x)\n}\n"
	seen := map[string]bool{}
	got, note := shrink(t.Context(), src, "", 100, func(s string) bool {
		if seen[s] || s == src {
			t.Errorf("repeated candidate:\n%s", s)
		}
		seen[s] = true
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, "p.go", s, 0)
		if err != nil {
			t.Fatal(err)
		}
		cfg := gotypes.Config{}
		if _, err := cfg.Check("main", set, []*ast.File{f}, nil); err != nil {
			t.Fatalf("invalid candidate: %v\n%s", err, s)
		}
		return false
	})
	if note != "" || src != got || !seen[strings.Replace(src, "\tprintln(x)\n", "", 1)] {
		t.Fatalf("unexpected result: %q, %q, %d checks", got, note, len(seen))
	}
}

func TestReduceLimitAndReplay(t *testing.T) {
	old := *flLimit
	defer func() { *flLimit = old }()
	*flLimit = 1
	modes, _ := parseModes("dev,release")
	first := stdoutDiff("edge 1", "edge 2").inMode(modes[1], interpResult{})
	checks, full := 0, 0
	got, replay, note := reduce(pairSource, modes, first, func(ctx context.Context, s string, ms []mode) comparison {
		if len(ms) == 1 {
			checks++
			if _, ok := ctx.Deadline(); !ok {
				t.Error("missing candidate deadline")
			}
		} else {
			full++
			if ctx.Err() != nil || (s == pairSource) != (full <= 2) {
				t.Errorf("unexpected repeat or replay %d: %q", full, s)
			}
		}
		return first
	})
	if checks != 1 || full != 3 || got == pairSource || !first.sameFailure(replay) || !strings.Contains(note, "check limit") {
		t.Errorf("got %q after %d checks and %d full comparisons: %s", got, checks, full, note)
	}
}

func TestReduceDeadline(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	got, note := shrink(ctx, pairSource, "", 50, func(string) bool {
		calls++
		cancel()
		return true // a timeout caused by cancellation must not be accepted
	})
	if calls != 1 || got != pairSource || !strings.Contains(note, "time limit") {
		t.Errorf("got %q after %d checks: %s", got, calls, note)
	}
}

func TestLabelProbeBudget(t *testing.T) {
	old := *flLimit
	defer func() { *flLimit = old }()
	*flLimit = 1
	modes, _ := parseModes("dev,release")
	first := stderrDiff("1", "2").inMode(modes[1], interpResult{})
	checks := 0
	got, replay, note := reduce(pairSource, modes, first, func(ctx context.Context, s string, ms []mode) comparison {
		if len(ms) != 2 {
			t.Fatal("unexpected check after the label probe")
		}
		if _, ok := ctx.Deadline(); ok {
			checks++
		}
		if s == pairSource {
			return first
		}
		label := marker.FindString(s) + " "
		return stderrDiff(label+"1", label+"2").inMode(modes[1], interpResult{})
	})
	if checks != 1 || !replay.reproduced || !strings.Contains(note, "check limit") || !marker.MatchString(got) {
		t.Errorf("%d checks, replay %v, note %q:\n%s", checks, replay.reproduced, note, got)
	}
}
