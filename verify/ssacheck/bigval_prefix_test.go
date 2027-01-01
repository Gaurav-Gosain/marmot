package ssacheck

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// reBVValue is what bvValues stands for.
var reBVValue = regexp.MustCompile(`%[\w.$-]+`)

// reBVOpLine is what bvOpMatch stands for, with the rest of the line as a
// group.
var reBVOpLine = regexp.MustCompile(`^\s*(?:((?:%[\w.$-]+)(?:\s*,\s*%[\w.$-]+)*)\s*=\s*)?"?([a-z_][\w.]*)"?(.*)$`)

// bvLineDiff says how bvOpMatch and bvValues differ from the expressions on
// line l, "" when they do not.
func bvLineDiff(l string) string {
	var got, want []string
	if results, name, rest, ok := bvOpMatch(l); ok {
		got = []string{results, name, rest}
	}
	if m := reBVOpLine.FindStringSubmatch(l); m != nil {
		want = m[1:]
	}
	if !slices.Equal(got, want) {
		return fmt.Sprintf("line %q: bvOpMatch %q, the expression %q", l, got, want)
	}
	if got, want := bvValues(nil, l), reBVValue.FindAllString(l, -1); !slices.Equal(got, want) {
		return fmt.Sprintf("line %q: bvValues %q, the expression %q", l, got, want)
	}
	return ""
}

// TestBVOpPrefix checks that bvOpMatch and bvValues find what the
// expressions find, on the lines of the BigVal tests and on random lines made of the
// characters the expressions care about.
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
	alphabet := []string{"%", "a", "Z", "_", "9", ".", "$", "-", ",", " ", "\t", "=", "\"", "(", ")", "^", ":", "llvm.load", "%1", "\f", "\v", "\xff", "é"}
	r := rand.New(rand.NewPCG(1, 2))
	for range 200000 {
		var b strings.Builder
		for range r.IntN(12) {
			b.WriteString(alphabet[r.IntN(len(alphabet))])
		}
		lines = append(lines, b.String())
	}
	for _, l := range lines {
		if d := bvLineDiff(l); d != "" {
			t.Fatal(d)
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
		if d := bvLineDiff(l); d != "" {
			t.Fatal(d)
		}
	})
}
