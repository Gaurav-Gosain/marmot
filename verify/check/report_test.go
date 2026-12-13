package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Artifact mutants for the go-bce certificate (plan exit criteria 3 and 4): the checker must
// reject an output that removes more than the report names, a report entry whose rule does
// not hold, and a report entry for a check that is still present.

func checkWithReport(t *testing.T, after, report string) []Result {
	t.Helper()
	dir := t.TempDir()
	a := filepath.Join(dir, "after.mlir")
	r := filepath.Join(dir, "bce.report")
	if err := os.WriteFile(a, []byte(after), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r, []byte(report), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err := CheckReport("testdata/b3_before.mlir", a, r)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func readTestdata(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// In b3_before.mlir, walk index 0 is go.index %v12[%v3] (B3 holds) and walk index 1 is
// go.index %v12[%a1] (no rule holds: %a1 is a parameter).
const secondIndex = "go.index %v12[%a1] len %v13, i16 : i64"

// The CFG must include the successors of go.defer_frame: with them missing, the blocks after
// it looked unreachable, every dominance question about them was answered yes, and a B2
// removal named a check on the other path as its dominating check.
func TestDeferFrameEdges(t *testing.T) {
	dir := t.TempDir()
	r := filepath.Join(dir, "bce.report")
	if err := os.WriteFile(r, []byte("t.deferred\t1\tB2\t0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err := CheckReport("testdata/deferframe_before.mlir", "testdata/deferframe_after_bad.mlir", r)
	if err != nil {
		t.Fatal(err)
	}
	if bad(rs) != 1 {
		t.Fatalf("want the B2 removal on the recover path rejected, got %v", rs)
	}
	if rs := run(t, "deferframe_before.mlir", "deferframe_after_bad.mlir"); bad(rs) != 1 {
		t.Fatalf("without a report: want the removal rejected, got %v", rs)
	}
}

// Successor operands whose types hold parentheses (a struct block argument) must be read:
// the old pattern stopped at the first parenthesis and dropped the operands of the edge.
func TestSuccessorStructOperands(t *testing.T) {
	succs, rest := successors(` ^bb1(%8, %9 : !llvm.struct<(ptr, i64, i64)>, i64)`)
	if len(succs) != 1 || succs[0].Block != "bb1" || len(succs[0].Operands) != 2 || succs[0].Operands[1] != "%9" {
		t.Fatalf("got %+v", succs)
	}
	if strings.Contains(rest, "%") {
		t.Fatalf("operands left in the op's own text: %q", rest)
	}
	succs, rest = successors(` %66 weights([1, 100]), ^bb7, ^bb5(%61, %63 : !llvm.ptr, i64)`)
	if len(succs) != 2 || succs[0].Block != "bb7" || len(succs[1].Operands) != 2 || !strings.Contains(rest, "%66") {
		t.Fatalf("got %+v, rest %q", succs, rest)
	}
}

func TestSymName(t *testing.T) {
	for in, want := range map[string]string{
		"\"main.f[p.Point\\C2\\B7197]\"": "main.f[p.Point\xc2\xb7197]",
		"main.g":                         "main.g",
		"\"a\\\\b\"":                     "a\\b",
		"\"x\\C2\"":                      "x\xc2",
	} {
		if got := symName(in); got != want {
			t.Errorf("symName(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestReportAccepted(t *testing.T) {
	rs := checkWithReport(t, readTestdata(t, "b3_after_ok.mlir"), "t.fill\t0\tB3\n")
	if bad(rs) != 0 || len(rs) != 1 {
		t.Fatalf("want one justified removal, got %v", rs)
	}
}

func TestReportMutants(t *testing.T) {
	ok := readTestdata(t, "b3_after_ok.mlir")
	if !strings.Contains(ok, secondIndex) {
		t.Fatal("testdata changed: second go.index not found")
	}
	extra := strings.Replace(ok, secondIndex, "go.index %v12[%a1] len %v13, i16 nocheck : i64", 1)
	for _, c := range []struct{ why, after, report, want string }{
		{"output removes a check the report does not name", extra, "t.fill\t0\tB3\n", "without a claim"},
		{"report claims a rule that does not hold", extra, "t.fill\t0\tB3\nt.fill\t1\tB3\n", "claimed B3"},
		{"report claims a check that is still present", ok, "t.fill\t0\tB3\nt.fill\t1\tB1\n", "claimed"},
		{"report names a walk index out of range", ok, "t.fill\t0\tB3\nt.fill\t7\tB1\n", "out of range"},
	} {
		rs := checkWithReport(t, c.after, c.report)
		found := false
		for _, r := range rs {
			if r.Rule == "" && strings.Contains(r.Why, c.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: not rejected (want %q): %v", c.why, c.want, rs)
		}
	}
}

// N3 moves the checks of %q and %p to %t and %s (the cursor's entry value); the check of
// %p1 = %p + 1 then has the root %s too and goes by N2.
func TestN3Accepted(t *testing.T) {
	rs := run(t, "n3_before.mlir", "n3_after_ok.mlir")
	if len(rs) != 1 || rs[0].Rule != "N2" {
		t.Fatalf("want one N2 removal, got %v", rs)
	}
	dir := t.TempDir()
	r := filepath.Join(dir, "bce.report")
	rep := "t.cursor\t0\tN3\nt.cursor\t1\tN3\nt.cursor\t2\tN3\nt.cursor\t2\tN2\t1\n"
	if err := os.WriteFile(r, []byte(rep), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err := CheckReport("testdata/n3_before.mlir", "testdata/n3_after_ok.mlir", r)
	if err != nil || bad(rs) != 0 {
		t.Fatalf("want the report accepted, got %v, %v", rs, err)
	}
	// The same output with a report that leaves out a move.
	if err := os.WriteFile(r, []byte("t.cursor\t0\tN3\nt.cursor\t2\tN3\nt.cursor\t2\tN2\t1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err = CheckReport("testdata/n3_before.mlir", "testdata/n3_after_ok.mlir", r)
	if err != nil || bad(rs) != 1 || !strings.Contains(rs[len(rs)-1].Why, "without an N3 claim") {
		t.Fatalf("want the unclaimed move rejected, got %v, %v", rs, err)
	}
}

// A check moved to one side of a merge, and checks left in place where N3 moves them, do
// not match what the rule gives: the checker fails closed.
func TestN3Rejected(t *testing.T) {
	for _, after := range []string{"n3_after_bad.mlir", "n3_after_unmoved.mlir"} {
		if _, err := CheckFiles("testdata/n3_before.mlir", "testdata/"+after); err == nil || !strings.Contains(err.Error(), "cannot match") {
			t.Errorf("%s: want a match failure, got %v", after, err)
		}
	}
}
