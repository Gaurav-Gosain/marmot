package ssacheck

import (
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// reBVOpLine is reBVOp as it was, with the rest of the line as a group.
var reBVOpLine = regexp.MustCompile(`^\s*(?:((?:%[\w.$-]+)(?:\s*,\s*%[\w.$-]+)*)\s*=\s*)?"?([a-z_][\w.]*)"?(.*)$`)

// bvOpLineMatch is the old match, with groups 1 to 3 as bvOpMatch gives them.
func bvOpLineMatch(t string) []string {
	m := reBVOpLine.FindStringSubmatch(t)
	if m == nil {
		return nil
	}
	return []string{m[0][:len(m[0])-len(m[3])], m[1], m[2], m[3]}
}

// TestBVOpPrefix checks that bvOpMatch finds what the whole-line regexp
// found, on the lines of the BigVal tests and on random lines made of the
// characters the two regexps care about.
func TestBVOpPrefix(t *testing.T) {
	var lines []string
	add := func(text string) {
		for l := range strings.SplitSeq(text, "\n") {
			lines = append(lines, strings.TrimSpace(l), l)
		}
	}
	add(bvBody)
	add(`%a, %b = "llvm.intr.foo"(%x) : (i64) -> (i64, i64)
%1 = llvm.mlir.constant(1 : i64) : i64
"llvm.intr.memmove"(%2, %a0, %3) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, i64) -> ()
%x.y$-1 , %z= go.nil_check %q
%1 =
= llvm.return
%1 = "unterminated
_op
9op
%1 = %2
"`)
	alphabet := []string{"%", "a", "Z", "_", "9", ".", "$", "-", ",", " ", "\t", "=", "\"", "(", ")", "^", ":", "llvm.load", "%1", "\xff", "é"}
	r := rand.New(rand.NewPCG(1, 2))
	for range 200000 {
		var b strings.Builder
		for range r.IntN(12) {
			b.WriteString(alphabet[r.IntN(len(alphabet))])
		}
		lines = append(lines, b.String())
	}
	for _, l := range lines {
		if got, want := bvOpMatch(l), bvOpLineMatch(l); !slices.Equal(got, want) {
			t.Fatalf("line %q: bvOpMatch %q, the whole-line regexp %q", l, got, want)
		}
	}
}

func FuzzBVOpPrefix(f *testing.F) {
	for l := range strings.SplitSeq(bvBody, "\n") {
		f.Add(l)
	}
	f.Fuzz(func(t *testing.T, l string) {
		if strings.Contains(l, "\n") {
			return // bvParse splits on newlines
		}
		if got, want := bvOpMatch(l), bvOpLineMatch(l); !slices.Equal(got, want) {
			t.Fatalf("line %q: bvOpMatch %q, the whole-line regexp %q", l, got, want)
		}
	})
}
