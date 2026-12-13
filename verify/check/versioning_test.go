package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The report Versioning.cpp would write for
//
//	for i := 0; i < n; i++ { _ = s[i] }
//
// The dropped check is i <u len(s) (ult): x = i = {0,+,1} with lo = hi = 0, coef 1, the term
// (1, btc); y = len(s), invariant.
func vFixture() VLoop {
	var l VLoop
	const src = `{"func": "main.f", "loop": "f.go:3:2",
	  "exprs": [
	    {"id": 0, "op": "const", "v": "0"},
	    {"id": 1, "op": "const", "v": "1"},
	    {"id": 2, "op": "sym", "text": "%btc"},
	    {"id": 3, "op": "sym", "text": "%len"},
	    {"id": 4, "op": "mul", "args": [1, 2]},
	    {"id": 5, "op": "add", "args": [4, 0]},
	    {"id": 6, "op": "const", "v": "1152921504606846976"},
	    {"id": 7, "op": "const", "v": "2305843009213693952"},
	    {"id": 8, "op": "const", "v": "-2305843009213693952"},
	    {"id": 9, "op": "sym", "text": "%p"},
	    {"id": 10, "op": "const", "v": "8"},
	    {"id": 11, "op": "mul", "args": [10, 2]},
	    {"id": 12, "op": "add", "args": [9, 11]},
	    {"id": 13, "op": "const", "v": "144115188075855872"}
	  ],
	  "btc": 2,
	  "checks": [
	    {"br": "f.go:3:30", "panic": "runtime.panicIndex", "kind": "ult",
	     "x": {"aff": {"value": 5, "lo": 0, "hi": 0, "coef": 1, "coefSign": "pos",
	                   "terms": [{"step": 1, "count": 2, "sign": "nonneg"}], "mn": 0, "mx": 5}},
	     "y": {"inv": 3}, "conds": [0, 1, 2, 3, 4, 5, 6]},
	    {"br": "f.go:4:9", "panic": "runtime.panicNil", "kind": "nil",
	     "x": {"aff": {"value": 9, "lo": 9, "hi": 9, "coef": 10, "coefSign": "pos",
	                   "terms": [{"step": 10, "count": 2, "sign": "nonneg"}], "mn": 9, "mx": 12}},
	     "conds": [7, 8, 9, 10, 11, 12]}
	  ],
	  "conds": [
	    {"pred": "ule", "lhs": 2, "rhs": 6},
	    {"pred": "sle", "lhs": 0, "rhs": 7},
	    {"pred": "sge", "lhs": 0, "rhs": 8},
	    {"pred": "sle", "lhs": 0, "rhs": 7},
	    {"pred": "sge", "lhs": 0, "rhs": 8},
	    {"pred": "sge", "lhs": 0, "rhs": 0},
	    {"pred": "slt", "lhs": 5, "rhs": 3},
	    {"pred": "ule", "lhs": 2, "rhs": 13},
	    {"pred": "sle", "lhs": 9, "rhs": 7},
	    {"pred": "sge", "lhs": 9, "rhs": 8},
	    {"pred": "sle", "lhs": 9, "rhs": 7},
	    {"pred": "sge", "lhs": 9, "rhs": 8},
	    {"pred": "sgt", "lhs": 9, "rhs": 0}
	  ],
	  "pruned": [{"cond": 3, "by": 1}],
	  "panics": {"original": 2, "fast": 0}}`
	if err := json.Unmarshal([]byte(src), &l); err != nil {
		panic(err)
	}
	return l
}

func TestVersionAccepted(t *testing.T) {
	l := vFixture()
	if bad := CheckVersionLoop(&l); len(bad) > 0 {
		t.Fatal(bad)
	}
	// through the file reader and a polynomial in another canonical form: btc*1 + 0 = 1*btc
	l.Exprs[5] = vExpr{ID: 5, Op: "add", Args: []int{0, 4}}
	l.Exprs[4] = vExpr{ID: 4, Op: "mul", Args: []int{2, 1}}
	b, _ := json.Marshal(l)
	p := filepath.Join(t.TempDir(), "v.jsonl")
	os.WriteFile(p, append(b, '\n'), 0o644)
	loops, checks, bad, err := CheckVersionReport(p)
	if err != nil || loops != 1 || checks != 2 || len(bad) > 0 {
		t.Fatalf("got %d loops, %d checks, %v, %v", loops, checks, bad, err)
	}
}

// Each mutant breaks one hypothesis of RuleV.lean; the checker must reject it.
func TestVersionRejected(t *testing.T) {
	for _, c := range []struct {
		why, want string
		mut       func(l *VLoop)
	}{
		{"a dropped term limit", "const_step_ok", func(l *VLoop) { l.Conds[0].Rhs = 7 }},
		{"the 2^60 limit off by one", "const_step_ok", func(l *VLoop) { l.Exprs[6].V = "1152921504606846977" }},
		{"the stay compare on mn in place of mx", "Stay.pre", func(l *VLoop) { l.Conds[6].Lhs = 0 }},
		{"no min x >= 0 for an unsigned check", "min x >= 0", func(l *VLoop) { l.Conds[5].Rhs = 1 }},
		{"a pruned cond whose by does not imply it", "does not imply", func(l *VLoop) {
			l.Pruned[0] = struct {
				Cond int `json:"cond"`
				By   int `json:"by"`
			}{6, 2}
		}},
		{"a pruned limit implied by a looser one", "does not imply", func(l *VLoop) {
			l.Conds = append(l.Conds, vCond{"ule", 2, 7}) // count <= 2^61 does not imply count <= 2^60
			l.Pruned[0].Cond, l.Pruned[0].By = 0, len(l.Conds)-1
		}},
		{"a dropped lo bound", "lo >= -2^61", func(l *VLoop) { l.Conds[2].Pred = "sgt"; l.Conds[4].Pred = "sgt" }},
		{"mx without the span", "mn and mx", func(l *VLoop) { l.Checks[0].X.Aff.Mx = 0 }},
		{"a nil check on mn >= 0 only", "nil_sound", func(l *VLoop) { l.Conds[12].Pred = "sge" }},
		{"the stride limit of 8 off (2^60/8 + 1)", "const_step_ok", func(l *VLoop) { l.Exprs[13].V = "144115188075855873" }},
		{"five terms", "at most 4", func(l *VLoop) {
			x := l.Checks[0].X.Aff
			x.Terms = append([]vTerm{{Step: 1, Count: 2, Sign: "nonneg"}, {Step: 1, Count: 2, Sign: "nonneg"}, {Step: 1, Count: 2, Sign: "nonneg"}, {Step: 1, Count: 2, Sign: "nonneg"}}, x.Terms...)
		}},
		{"a panic exit the report does not list", "drops 3 panic exits", func(l *VLoop) { l.Panics.Original = 3 }},
	} {
		l := vFixture()
		c.mut(&l)
		bad := CheckVersionLoop(&l)
		if !strings.Contains(strings.Join(bad, "\n"), c.want) {
			t.Errorf("%s: not rejected with %q, got %q", c.why, c.want, bad)
		}
	}
}

// A derived latch count (latch_count): btc = (n - s + 3) /u 4 - 1 with the guard s < n and
// n <= 2^63 - 1 - 4. The fixture's btc becomes that expression.
func vLatchFixture() VLoop {
	l := vFixture()
	l.Exprs = append(l.Exprs,
		vExpr{ID: 14, Op: "sym", Text: "%s"}, vExpr{ID: 15, Op: "sym", Text: "%n"},
		vExpr{ID: 16, Op: "const", V: "4"}, vExpr{ID: 17, Op: "const", V: "3"},
		vExpr{ID: 18, Op: "const", V: "-1"}, vExpr{ID: 19, Op: "mul", Args: []int{18, 14}},
		vExpr{ID: 20, Op: "add", Args: []int{17, 15, 19}},
		vExpr{ID: 21, Op: "other", Kind: "udiv", Text: "((3 + %n + (-1 * %s)) /u 4)", Args: []int{20, 16}},
		vExpr{ID: 22, Op: "const", V: "9223372036854775803"})
	l.Exprs[2] = vExpr{ID: 2, Op: "add", Args: []int{18, 21}}
	l.Conds = append(l.Conds, vCond{"slt", 14, 15}, vCond{"sle", 15, 22})
	l.Latch = &vLatch{Start: 14, N: 15, Step: 4}
	return l
}

func TestVersionLatch(t *testing.T) {
	l := vLatchFixture()
	if bad := CheckVersionLoop(&l); len(bad) > 0 {
		t.Fatal(bad)
	}
	n := len(l.Conds)
	for _, c := range []struct {
		why string
		mut func(l *VLoop)
	}{
		{"s <= n in place of s < n", func(l *VLoop) { l.Conds[n-2].Pred = "sle" }},
		{"no upper guard on n", func(l *VLoop) { l.Conds = l.Conds[:n-1] }},
		{"the upper guard off by one", func(l *VLoop) { l.Exprs[22].V = "9223372036854775804" }},
		{"the numerator without step - 1", func(l *VLoop) { l.Exprs[17].V = "0" }},
		{"a division by another step", func(l *VLoop) { l.Latch.Step = 8 }},
		{"btc without the - 1", func(l *VLoop) { l.Exprs[2] = vExpr{ID: 2, Op: "add", Args: []int{0, 21}} }},
		{"a zero step", func(l *VLoop) { l.Latch.Step = 0 }},
		{"start and n swapped", func(l *VLoop) { l.Latch.Start, l.Latch.N = 15, 14 }},
	} {
		l := vLatchFixture()
		c.mut(&l)
		if bad := CheckVersionLoop(&l); !strings.Contains(strings.Join(bad, "\n"), "latch count") {
			t.Errorf("%s: not rejected, got %q", c.why, bad)
		}
	}
}

// The row cut of a blocked loop (tests/run/opt/loops_vector_tail.go): lo = hi is a recurrence
// {%a,+,%t}<%outer> of an enclosing loop, and mx = {%a + btc,+,%t}<%outer>, which is hi + btc
// only when recurrences are a + b*k of their loop.
func TestVersionOuterAddrec(t *testing.T) {
	l := vFixture()
	l.Exprs = append(l.Exprs,
		vExpr{ID: 14, Op: "sym", Text: "%a"}, vExpr{ID: 15, Op: "sym", Text: "%t"},
		vExpr{ID: 16, Op: "other", Kind: "addrec", Text: "{%a,+,%t}<%outer>", Args: []int{14, 15}},
		vExpr{ID: 17, Op: "add", Args: []int{14, 2}},
		vExpr{ID: 18, Op: "other", Kind: "addrec", Text: "{(%a + %btc),+,%t}<%outer>", Args: []int{17, 15}})
	x := l.Checks[0].X.Aff
	x.Lo, x.Hi, x.Mn, x.Mx = 16, 16, 16, 18
	l.Conds = append(l.Conds, vCond{"sle", 16, 7}, vCond{"sge", 16, 8}, vCond{"sge", 16, 0}, vCond{"slt", 18, 3})
	if bad := CheckVersionLoop(&l); len(bad) > 0 {
		t.Fatal(bad)
	}
	l.Exprs[18].Text = "{(%a + %btc),+,%t}<%other>" // a recurrence of another loop
	if bad := CheckVersionLoop(&l); !strings.Contains(strings.Join(bad, "\n"), "mn and mx") {
		t.Fatalf("mx over another loop's recurrence is not rejected: %q", bad)
	}
}

// Equal steps: s[len(s)-1-i] style, x = {a,+,1}, y = {b,+,1}, d = b - a.
func TestVersionStride(t *testing.T) {
	var l VLoop
	const src = `{"func": "main.g", "loop": "g.go:2:2",
	  "exprs": [
	    {"id": 0, "op": "const", "v": "0"}, {"id": 1, "op": "const", "v": "1"},
	    {"id": 2, "op": "sym", "text": "%btc"}, {"id": 3, "op": "sym", "text": "%a"},
	    {"id": 4, "op": "sym", "text": "%b"}, {"id": 5, "op": "add", "args": [3, 2]},
	    {"id": 6, "op": "add", "args": [4, 2]}, {"id": 7, "op": "const", "v": "-1"},
	    {"id": 8, "op": "mul", "args": [7, 3]}, {"id": 9, "op": "add", "args": [4, 8]},
	    {"id": 10, "op": "const", "v": "1152921504606846976"},
	    {"id": 11, "op": "const", "v": "2305843009213693952"}, {"id": 12, "op": "const", "v": "-2305843009213693952"}
	  ],
	  "btc": 2,
	  "checks": [{"br": "g.go:2:20", "panic": "runtime.panicIndex", "kind": "stride", "stay": "ult", "d": 9,
	    "x": {"aff": {"value": 5, "lo": 3, "hi": 3, "coef": 1, "coefSign": "pos", "terms": [{"step": 1, "count": 2, "sign": "nonneg"}], "mn": 3, "mx": 5}},
	    "y": {"aff": {"value": 6, "lo": 4, "hi": 4, "coef": 1, "coefSign": "pos", "terms": [{"step": 1, "count": 2, "sign": "nonneg"}], "mn": 4, "mx": 6}}}],
	  "conds": [
	    {"pred": "ule", "lhs": 2, "rhs": 10},
	    {"pred": "sle", "lhs": 3, "rhs": 11}, {"pred": "sge", "lhs": 3, "rhs": 12},
	    {"pred": "sle", "lhs": 4, "rhs": 11}, {"pred": "sge", "lhs": 4, "rhs": 12},
	    {"pred": "sge", "lhs": 3, "rhs": 0},
	    {"pred": "slt", "lhs": 0, "rhs": 9}
	  ],
	  "panics": {"original": 1, "fast": 0}}`
	if err := json.Unmarshal([]byte(src), &l); err != nil {
		t.Fatal(err)
	}
	if bad := CheckVersionLoop(&l); len(bad) > 0 {
		t.Fatal(bad)
	}
	l.Conds[6].Pred = "sle" // 0 <= d for a strict stay
	if bad := CheckVersionLoop(&l); !strings.Contains(strings.Join(bad, "\n"), "Stay.preD") {
		t.Fatalf("0 <= d for x <u y is not rejected: %q", bad)
	}
}

// backend's additions: a growth branch is not a panic exit; a cond ScalarEvolution proved
// (known) satisfies a guard and is counted as trusted.
func TestVersionGrowthKnown(t *testing.T) {
	l := vFixture()
	l.Checks[1].Growth = true
	l.Checks[1].Panic = ""
	l.Panics.Original = 1
	l.Known = []int{6}
	bad, trusted := checkVersionLoop(&l)
	if len(bad) > 0 || trusted != 1 {
		t.Fatalf("got %v, %d trusted", bad, trusted)
	}
	l.Panics.Original = 2 // the growth branch counted as an exit
	if bad, _ := checkVersionLoop(&l); len(bad) == 0 {
		t.Fatal("a growth branch counted as a panic exit is not rejected")
	}
}

// Pruning by a strict bound and through a chain (golang.org/x/sys/unix.UnixRights in tests/run):
// x > 0 implies x >= -2^61, and a cond pruned by a pruned cond holds by transitivity.
func TestVersionPruneStrictChain(t *testing.T) {
	l := vFixture()
	// cond 2 (0 >= -2^61) pruned by a new "0 > -1"; cond 4 (the same) pruned by cond 2
	l.Exprs = append(l.Exprs, vExpr{ID: 14, Op: "const", V: "-1"})
	l.Conds = append(l.Conds, vCond{"sgt", 0, 14})
	n := len(l.Conds) - 1
	l.Pruned = append(l.Pruned, struct {
		Cond int `json:"cond"`
		By   int `json:"by"`
	}{2, n}, struct {
		Cond int `json:"cond"`
		By   int `json:"by"`
	}{4, 2})
	if bad := CheckVersionLoop(&l); len(bad) > 0 {
		t.Fatal(bad)
	}
	l.Conds[n].Pred = "slt" // 0 < -1 is no lower bound: must not imply
	if bad := CheckVersionLoop(&l); len(bad) == 0 {
		t.Fatal("a pruned lower bound implied by an upper bound is not rejected")
	}
}

// The report for a blocked loop (backend/test/loops/versioning-minmax.mlir, -loops-bcv-minmax):
//
//	for jj := 0; jj < n; jj += 64 { for j := jj; j < min(jj+64, n); j++ { _ = c[j] } }
//
// The checked value j = {{0,+,64}<outer>,+,1}<inner> has the count -1 - jj + smin(jj+64, n),
// which varies in the outer loop; end = -1 + smin(jj+64, n). The bound is mx =
// smin(64*btc + 63, n - 1) (expr 14).
const vMMSrc = "{\"func\":\"blk\",\"loop\":\"blk.go:3:2\",\"exprs\":[{\"id\":0,\"op\":\"const\",\"v\":\"-1\"},{\"id\":1,\"op\":\"const\",\"v\":\"63\"},{\"id\":2,\"op\":\"sym\",\"text\":\"%u0\"},{\"id\":3,\"op\":\"add\",\"args\":[1,2]},{\"id\":4,\"op\":\"const\",\"v\":\"64\"},{\"id\":5,\"op\":\"other\",\"kind\":\"udiv\",\"text\":\"((63 + %2) /u 64)\",\"args\":[3,4]},{\"id\":6,\"op\":\"add\",\"args\":[0,5]},{\"id\":7,\"op\":\"const\",\"v\":\"0\"},{\"id\":8,\"op\":\"other\",\"kind\":\"addrec\",\"text\":\"{0,+,64}<%.preheader5>\",\"args\":[7,4]},{\"id\":9,\"op\":\"const\",\"v\":\"1\"},{\"id\":10,\"op\":\"other\",\"kind\":\"addrec\",\"text\":\"{{0,+,64}<%.preheader5>,+,1}<nuw><nsw><%.preheader>\",\"args\":[8,9]},{\"id\":11,\"op\":\"mul\",\"args\":[4,5]},{\"id\":12,\"op\":\"add\",\"args\":[0,11]},{\"id\":13,\"op\":\"add\",\"args\":[0,2]},{\"id\":14,\"op\":\"other\",\"kind\":\"smin\",\"text\":\"((-1 + (64 * ((63 + %2) /u 64))<nuw>) smin (-1 + %2))\",\"args\":[12,13]},{\"id\":15,\"op\":\"other\",\"kind\":\"addrec\",\"text\":\"{64,+,64}<%.preheader5>\",\"args\":[4,4]},{\"id\":16,\"op\":\"const\",\"v\":\"-64\"},{\"id\":17,\"op\":\"other\",\"kind\":\"addrec\",\"text\":\"{(-1 + %2),+,-64}<%.preheader5>\",\"args\":[13,16]},{\"id\":18,\"op\":\"mul\",\"args\":[16,5]},{\"id\":19,\"op\":\"add\",\"args\":[1,18,2]},{\"id\":20,\"op\":\"add\",\"args\":[16,11]},{\"id\":21,\"op\":\"other\",\"kind\":\"addrec\",\"text\":\"{63,+,64}<%.preheader5>\",\"args\":[1,4]},{\"id\":22,\"op\":\"other\",\"kind\":\"addrec\",\"text\":\"{-1,+,-64}<%.preheader5>\",\"args\":[0,16]},{\"id\":23,\"op\":\"other\",\"kind\":\"smin\",\"text\":\"({64,+,64}<%.preheader5> smin %2)\",\"args\":[15,2]},{\"id\":24,\"op\":\"add\",\"args\":[22,23]},{\"id\":25,\"op\":\"add\",\"args\":[0,23]},{\"id\":26,\"op\":\"sym\",\"text\":\"%u1\"},{\"id\":27,\"op\":\"const\",\"v\":\"9223372036854775743\"},{\"id\":28,\"op\":\"const\",\"v\":\"18014398509481984\"},{\"id\":29,\"op\":\"const\",\"v\":\"2305843009213693952\"},{\"id\":30,\"op\":\"const\",\"v\":\"-2305843009213693952\"},{\"id\":31,\"op\":\"other\",\"kind\":\"smin\",\"text\":\"(63 smin (63 + (-64 * ((63 + %2) /u 64)) + %2))\",\"args\":[1,19]},{\"id\":32,\"op\":\"other\",\"kind\":\"smin\",\"text\":\"(63 smin (-1 + %2))\",\"args\":[1,13]},{\"id\":33,\"op\":\"const\",\"v\":\"1152921504606846976\"}],\"btc\":6,\"latch\":{\"start\":7,\"n\":2,\"step\":64},\"checks\":[{\"br\":\"\",\"panic\":\"panicIndex\",\"kind\":\"ult\",\"x\":{\"mm\":{\"value\":10,\"mn\":7,\"mx\":14,\"leaves\":[{\"value\":15,\"side\":{\"aff\":{\"value\":15,\"lo\":4,\"hi\":4,\"coef\":4,\"coefSign\":\"pos\",\"terms\":[{\"step\":4,\"count\":6,\"sign\":\"nonneg\"}],\"mn\":4,\"mx\":11}}},{\"value\":2,\"side\":{\"inv\":2}},{\"value\":1,\"side\":{\"inv\":1}},{\"value\":17,\"side\":{\"aff\":{\"value\":17,\"lo\":13,\"hi\":13,\"coef\":16,\"coefSign\":\"neg\",\"terms\":[{\"step\":16,\"count\":6,\"sign\":\"nonpos\"}],\"mn\":19,\"mx\":13}}},{\"value\":8,\"side\":{\"aff\":{\"value\":8,\"lo\":7,\"hi\":7,\"coef\":4,\"coefSign\":\"pos\",\"terms\":[{\"step\":4,\"count\":6,\"sign\":\"nonneg\"}],\"mn\":7,\"mx\":20}}},{\"value\":21,\"side\":{\"aff\":{\"value\":21,\"lo\":1,\"hi\":1,\"coef\":4,\"coefSign\":\"pos\",\"terms\":[{\"step\":4,\"count\":6,\"sign\":\"nonneg\"}],\"mn\":1,\"mx\":12}}},{\"value\":13,\"side\":{\"inv\":13}}],\"inner\":[{\"rec\":10,\"count\":24,\"end\":25}]}},\"y\":{\"inv\":26},\"conds\":[2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22,23,24,25,26,27,28,29,30,31,32,33],\"loadConds\":[]}],\"loads\":[],\"conds\":[{\"pred\":\"slt\",\"lhs\":7,\"rhs\":2},{\"pred\":\"sle\",\"lhs\":2,\"rhs\":27},{\"pred\":\"ule\",\"lhs\":6,\"rhs\":28},{\"pred\":\"sle\",\"lhs\":4,\"rhs\":29},{\"pred\":\"sge\",\"lhs\":4,\"rhs\":30},{\"pred\":\"sle\",\"lhs\":4,\"rhs\":29},{\"pred\":\"sge\",\"lhs\":4,\"rhs\":30},{\"pred\":\"sge\",\"lhs\":4,\"rhs\":30},{\"pred\":\"sle\",\"lhs\":11,\"rhs\":29},{\"pred\":\"sge\",\"lhs\":2,\"rhs\":30},{\"pred\":\"sle\",\"lhs\":2,\"rhs\":29},{\"pred\":\"ule\",\"lhs\":6,\"rhs\":28},{\"pred\":\"sle\",\"lhs\":13,\"rhs\":29},{\"pred\":\"sge\",\"lhs\":13,\"rhs\":30},{\"pred\":\"sle\",\"lhs\":13,\"rhs\":29},{\"pred\":\"sge\",\"lhs\":13,\"rhs\":30},{\"pred\":\"sge\",\"lhs\":31,\"rhs\":7},{\"pred\":\"sle\",\"lhs\":32,\"rhs\":33},{\"pred\":\"sge\",\"lhs\":4,\"rhs\":30},{\"pred\":\"sle\",\"lhs\":11,\"rhs\":29},{\"pred\":\"sge\",\"lhs\":2,\"rhs\":30},{\"pred\":\"sle\",\"lhs\":2,\"rhs\":29},{\"pred\":\"ule\",\"lhs\":6,\"rhs\":28},{\"pred\":\"sle\",\"lhs\":7,\"rhs\":29},{\"pred\":\"sge\",\"lhs\":7,\"rhs\":30},{\"pred\":\"sle\",\"lhs\":7,\"rhs\":29},{\"pred\":\"sge\",\"lhs\":7,\"rhs\":30},{\"pred\":\"ule\",\"lhs\":6,\"rhs\":28},{\"pred\":\"sle\",\"lhs\":1,\"rhs\":29},{\"pred\":\"sge\",\"lhs\":1,\"rhs\":30},{\"pred\":\"sle\",\"lhs\":1,\"rhs\":29},{\"pred\":\"sge\",\"lhs\":1,\"rhs\":30},{\"pred\":\"sge\",\"lhs\":7,\"rhs\":7},{\"pred\":\"slt\",\"lhs\":14,\"rhs\":26}],\"loadConds\":[],\"pruned\":[{\"cond\":1,\"by\":10},{\"cond\":9,\"by\":0},{\"cond\":11,\"by\":2},{\"cond\":14,\"by\":12},{\"cond\":15,\"by\":13},{\"cond\":19,\"by\":8},{\"cond\":20,\"by\":0},{\"cond\":21,\"by\":10},{\"cond\":22,\"by\":2},{\"cond\":27,\"by\":2}],\"known\":[3,4,5,6,7,17,18,23,24,25,26,28,29,30,31,32],\"preds\":[],\"panics\":{\"original\":1,\"fast\":0}}"

func vMMFixture() VLoop {
	var l VLoop
	if err := json.Unmarshal([]byte(vMMSrc), &l); err != nil {
		panic(err)
	}
	return l
}

func TestVersionMinMax(t *testing.T) {
	l := vMMFixture()
	if bad := CheckVersionLoop(&l); len(bad) > 0 {
		t.Fatal(bad)
	}
	// Each mutant breaks one hypothesis of the min/max section of RuleV.lean.
	for _, c := range []struct {
		why, want string
		mut       func(l *VLoop)
	}{
		{"mx of one smin operand only", "minmax_range", func(l *VLoop) { l.Checks[0].X.MM.Mx = 12 }},
		{"smax in place of smin", "(min/max)", func(l *VLoop) { l.Exprs[14].Kind = "smax" }},
		{"mn of the upper form", "minmax_range", func(l *VLoop) { l.Checks[0].X.MM.Mn = 14 }},
		{"a dropped leaf guard (lo <= 2^61)", "lo <= 2^61", func(l *VLoop) { l.Conds[12].Rhs = 33; l.Conds[14].Rhs = 33 }},
		{"a looser smin operand guard (n <= 2^63-65 for n <= 2^61)", "min_word", func(l *VLoop) { l.Conds[10].Rhs = 27 }},
		{"a dropped count >= 0 guard", "inner_word", func(l *VLoop) { l.Conds[16].Rhs = 30 }},
		{"end without the count", "last_bound", func(l *VLoop) { l.Checks[0].X.MM.Inner[0].End = 8 }},
		{"a step of 2", "step is not 1", func(l *VLoop) { l.Exprs[9].V = "2" }},
		{"umin of operands not checked nonnegative", "(min/max)", func(l *VLoop) { l.Exprs[23].Kind = "umin" }},
		{"a leaf the report does not list", "no reported leaf", func(l *VLoop) { l.Checks[0].X.MM.Leaves = l.Checks[0].X.MM.Leaves[:2] }},
		{"no inner recurrence", "no inner recurrence", func(l *VLoop) { l.Checks[0].X.MM.Inner = nil }},
		{"mx as a sum of leaf bounds (words that may wrap)", "minmax_range", func(l *VLoop) {
			l.Exprs = append(l.Exprs, vExpr{ID: 34, Op: "add", Args: []int{12, 13, 12, 13}})
			l.Checks[0].X.MM.Mx = 34
			l.Conds[33].Lhs = 34
		}},
	} {
		l := vMMFixture()
		c.mut(&l)
		bad := CheckVersionLoop(&l)
		if !strings.Contains(strings.Join(bad, "\n"), c.want) {
			t.Errorf("%s: not rejected with %q, got %q", c.why, c.want, bad)
		}
	}
}
