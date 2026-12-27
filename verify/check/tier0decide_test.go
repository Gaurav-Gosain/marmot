package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// loopMIR is a range loop over n = %0: the counter %2 enters at ENTRY, i = %2 + 1 is tested
// i <s n in ^1, and ^2 holds the bounds check i <u n.
const loopMIR = `func @loop
^0(%0):
  %1 = const.64 imm=ENTRY
  br.64 ^1(%1)
^1(%2):
  %3 = const.64 imm=1
  %4 = add.64 %2 %3
  %5 = icmp.64 aux=2 %4 %0
  condbr.1 %5 ^2() ^4()
^2():
  %6 = icmp.64 aux=6 %4 %0
  condbr.1 %6 ^3() ^5()
^3():
  br.64 ^1(%4)
^4():
  ret.64
^5():
  unreachable.64
DECIDE
end
`

// diamondMIR: ^1 and ^2 are the two sides of x == 0; ^2 tests x == 0 again and goes on to
// ^3 too, so ^3 joins ^1 and ^2 and tests x == 0 once more.
const diamondMIR = `func @diamond
^0(%0):
  %1 = const.64
  %2 = icmp.64 %0 %1
  condbr.1 %2 ^1() ^2()
^1():
  br.64 ^3()
^2():
  %3 = icmp.64 %0 %1
  condbr.1 %3 ^5() ^3()
^3():
  %4 = icmp.64 %0 %1
  condbr.1 %4 ^4() ^5()
^4():
  ret.64
^5():
  ret.64
DECIDE
end
`

// rangeMIR: %2 = %0 & MASK tested %2 <u 256.
const rangeMIR = `func @table
^0(%0):
  %1 = const.64 imm=MASK
  %2 = and.64 %0 %1
  %3 = const.64 imm=256
  %4 = icmp.64 aux=6 %2 %3
  condbr.1 %4 ^1() ^2()
^1():
  ret.64
^2():
  unreachable.64
decide ^0 true
end
`

// dupMIR: ^0 branches to ^1 on both sides of a switch, then ^1 tests x == 0.
const dupMIR = `func @dup
^0(%0):
  %1 = const.64
  switch.64 %0 0:^1() 1:^1() default:^2()
^1():
  %2 = icmp.64 %0 %1
  condbr.1 %2 ^2() ^2()
^2():
  ret.64
decide ^1 true
end
`

// nestedMIR: the outer counter %1 enters at 2^63 - 2 and steps by i = %1 + 1 = %3 where
// i <s n (%0); the inner counter %4 enters at ENTRY in ^2. j = %4 + 1 is tested j <s len
// (%9) in ^3, and ^4 holds the bounds check j <u len.
const nestedMIR = `func @nested
^0(%0, %9):
  %2 = const.64 imm=9223372036854775806
  br.64 ^1(%2)
^1(%1):
  %10 = const.64 imm=1
  %3 = add.64 %1 %10
  %11 = icmp.64 aux=2 %3 %0
  condbr.1 %11 ^2() ^7()
^2():
  br.64 ^3(ENTRY)
^3(%4):
  %5 = add.64 %4 %10
  %6 = icmp.64 aux=2 %5 %9
  condbr.1 %6 ^4() ^6()
^4():
  %7 = icmp.64 aux=6 %5 %9
  condbr.1 %7 ^5() ^7()
^5():
  br.64 ^3(%5)
^6():
  br.64 ^1(%3)
^7():
  ret.64
WIDTHdecide ^4 true
end
`

// countMIR: a count n (%3) bounded by the loop test n <s len (%0) and passed back through
// a merge (%8) either as is or as n + 1 (%6, computed in ADDBLOCK). ^2 holds the bounds check
// n <u len.
const countMIR = `func @count
^0(%0):
  %1 = const.64
  %2 = const.64 imm=1
  br.64 ^1(%1)
^1(%3):
ADD1  %4 = icmp.64 aux=2 %3 %0
  condbr.1 %4 ^2() ^6()
^2():
  %5 = icmp.64 aux=6 %3 %0
  condbr.1 %5 ^3() ^7()
^3():
  %7 = icmp.64 %3 %1
  condbr.1 %7 ^4(%3) ^5()
^4(%8):
  br.64 ^1(%8)
^5():
ADD5  br.64 ^4(%6)
^6():
  ret.64
^7():
  unreachable.64
decide ^2 true
end
`

func runT0(t *testing.T, text string) (int, []string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "r.txt")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	_, n, bad, err := CheckTier0Decide(p)
	if err != nil {
		t.Fatal(err)
	}
	return n, bad
}

func TestTier0Decide(t *testing.T) {
	r := strings.NewReplacer
	cases := []struct {
		name, text string
		ok         bool
	}{
		// A range loop from -1: i is nonnegative, so i <s n gives i <u n.
		{"loop", r("ENTRY", "-1", "DECIDE", "decide ^2 true").Replace(loopMIR), true},
		{"loop wrong side", r("ENTRY", "-1", "DECIDE", "decide ^2 false").Replace(loopMIR), false},
		// Mutant: the counter enters at 2^63 - 1 (the old rule took it); i wraps to -2^63.
		{"loop from maxint", r("ENTRY", "9223372036854775807", "DECIDE", "decide ^2 true").Replace(loopMIR), false},
		{"loop from 2^63-2", r("ENTRY", "9223372036854775806", "DECIDE", "decide ^2 true").Replace(loopMIR), true},
		// Mutant: a counter that enters below -1.
		{"loop from -2", r("ENTRY", "-2", "DECIDE", "decide ^2 true").Replace(loopMIR), false},
		// The loop test itself is not implied by anything.
		{"loop test", r("ENTRY", "-1", "DECIDE", "decide ^1 true").Replace(loopMIR), false},
		// x == 0 is false on the false edge into ^2, true on the true edge.
		{"inverse fact", r("DECIDE", "decide ^2 false").Replace(diamondMIR), true},
		{"inverse fact wrong side", r("DECIDE", "decide ^2 true").Replace(diamondMIR), false},
		// Mutant: ^1's fact does not dominate the join ^3.
		{"join", r("DECIDE", "decide ^3 true").Replace(diamondMIR), false},
		{"mask 255", r("MASK", "255").Replace(rangeMIR), true},
		// Mutant: a mask of 256 leaves 256 itself possible.
		{"mask 256", r("MASK", "256").Replace(rangeMIR), false},
		// Mutant: two edges into ^1 give it no edge fact.
		{"two edges", dupMIR, false},
		// The inner counter enters at the outer index after the outer test i <s n: in range.
		{"nested guarded", r("ENTRY", "%3", "WIDTH", "").Replace(nestedMIR), true},
		// Mutant: the outer index before any test may be 2^63 - 1 (the old rule took it).
		{"nested unguarded", r("ENTRY", "%3", "WIDTH", "", "condbr.1 %11 ^2() ^7()", "br.64 ^2()").Replace(nestedMIR), false},
		// A value of 32 bits is in range without a test; one of 63 bits may be 2^63 - 1.
		{"narrow 32", r("ENTRY", "%12", "WIDTH", "width %12 32\n", "^0(%0, %9):", "^0(%0, %9, %12):", "condbr.1 %11 ^2() ^7()", "br.64 ^2()").Replace(nestedMIR), true},
		{"narrow 63", r("ENTRY", "%12", "WIDTH", "width %12 63\n", "^0(%0, %9):", "^0(%0, %9, %12):", "condbr.1 %11 ^2() ^7()", "br.64 ^2()").Replace(nestedMIR), false},
		// n + 1 where n <s len holds: no wrap (add_guarded), so n stays nonnegative.
		{"guarded add", r("ADD1", "", "ADD5", "  %6 = add.64 %3 %2\n").Replace(countMIR), true},
		// Mutant: n + 1 computed before the test may wrap.
		{"unguarded add", r("ADD1", "  %6 = add.64 %3 %2\n", "ADD5", "").Replace(countMIR), false},
		// Mutant: a float is not an integer.
		{"float", r("ENTRY", "%12", "WIDTH", "width %12 0\n", "^0(%0, %9):", "^0(%0, %9, %12):", "condbr.1 %11 ^2() ^7()", "br.64 ^2()").Replace(nestedMIR), false},
	}
	for _, c := range cases {
		n, bad := runT0(t, c.text)
		if n == 0 {
			t.Errorf("%s: no decisions read", c.name)
		}
		if (len(bad) == 0) != c.ok {
			t.Errorf("%s: accepted %v, want %v (%v)", c.name, len(bad) == 0, c.ok, bad)
		}
	}
}

// Later decisions see the branches earlier ones decided: a dropped edge no longer passes its
// value to a parameter. ^0 sends the counter in at -1 when x & 255 <u 256 (always) and at
// 2^63 - 1 otherwise.
func TestTier0DecideOrder(t *testing.T) {
	text := `func @order
^0(%0):
  %1 = const.64 imm=-1
  %2 = const.64 imm=9223372036854775807
  %3 = const.64 imm=255
  %4 = and.64 %0 %3
  %10 = const.64 imm=256
  %11 = icmp.64 aux=6 %4 %10
  condbr.1 %11 ^2(%1) ^1(%2)
^1(%12):
  br.64 ^2(%12)
^2(%5):
  %6 = const.64 imm=1
  %7 = add.64 %5 %6
  %8 = icmp.64 aux=2 %7 %0
  condbr.1 %8 ^3() ^5()
^3():
  %9 = icmp.64 aux=6 %7 %0
  condbr.1 %9 ^4() ^6()
^4():
  br.64 ^2(%7)
^5():
  ret.64
^6():
  unreachable.64
DECIDE
end
`
	if _, bad := runT0(t, strings.Replace(text, "DECIDE", "decide ^0 true\ndecide ^3 true", 1)); len(bad) != 0 {
		t.Errorf("rejected after the entry branch was decided: %v", bad)
	}
	// Mutant: without the first decision the edge from ^1 passes 2^63 - 1.
	if _, bad := runT0(t, strings.Replace(text, "DECIDE", "decide ^3 true", 1)); len(bad) == 0 {
		t.Error("a counter that may enter at 2^63 - 1 is accepted")
	}
}

func TestTier0ParseErrors(t *testing.T) {
	for _, text := range []string{
		"decide ^1 true\nend\n",
		"func @f\n^1():\n  ret.64\nend\n",
		"func @f\n^0():\n  ret.64\n",
		"func @f\n^0():\n  ret.64\ndecide ^0 maybe\nend\n",
	} {
		p := filepath.Join(t.TempDir(), "r.txt")
		os.WriteFile(p, []byte(text), 0o644)
		if _, _, _, err := CheckTier0Decide(p); err == nil {
			t.Errorf("no error for %q", text)
		}
	}
}

func TestLoopBounds(t *testing.T) {
	const report = `func @offset
^0():
  %0 = const.64 imm=1
  %1 = const.64 imm=4
  %2 = const.64 imm=12
  br.64 ^1(%0, %2, %2)
^1(%3, %4, %5):
  %6 = icmp.64 aux=2 %3 %1
  condbr.64 %6 ^2() ^4()
^2():
  %7 = mul.64 %3 %1
  %8 = sub.64 %7 %0
  %9 = icmp.64 aux=9 %8 %4
  condbr.64 %9 ^4() ^3()
^3():
  %10 = add.64 %3 %0
  br.64 ^1(%10, %5, %4)
^4():
  ret.64
decide ^2 false
end
`
	for _, tc := range []struct {
		name, from, to string
		ok             bool
	}{
		{"permutation", "", "", true},
		{"short second slice", "%0, %2, %2", "%0, %2, %1", false},
		{"underflow", "sub.64 %7 %0", "sub.64 %7 %2", false},
		{"overflow", "imm=4", "imm=4294967296", false},
		{"last element", "imm=12", "imm=11", false},
		{"unguarded", "condbr.64 %6 ^2() ^4()", "br.64 ^2()", false},
	} {
		n, bad := runT0(t, strings.Replace(report, tc.from, tc.to, 1))
		if n != 1 || (len(bad) == 0) != tc.ok {
			t.Errorf("%s got %d decisions and %v", tc.name, n, bad)
		}
	}
}
