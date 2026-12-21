package main

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/envtab"
)

// The failure log keeps the full build output of the first failing check and
// of the shrunk program, and stays within failLogMax.
func TestFailLog(t *testing.T) {
	out := string(failLog(4252, "compile error: marmot-backend failed: exit status 1",
		"marmot build -o got p.go\nline 1 of the error\nline 2 of the error\n", "stdout differs", "shrunk output\n"))
	for _, want := range []string{"seed 4252: compile error", "line 2 of the error", "== shrunk program: stdout differs", "shrunk output"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(string(failLog(1, "exit 1, want 0", "x", "", "")), "shrunk program") {
		t.Error("a log without shrinking names a shrunk program")
	}
	big := string(failLog(1, "compile error", strings.Repeat("x", 3*failLogMax), "", ""))
	if len(big) != failLogMax || !strings.HasSuffix(big, "[cut: the log is longer than 64 KB]\n") {
		t.Errorf("capped log: %d bytes, tail %q", len(big), big[len(big)-40:])
	}
}

// Programs that panic the same way differ after the panic line (gc's
// [signal ...] line, frame offsets); the shrinker once drifted to such a
// pair from a compile error (seed 4251). They now compare equal.
func TestNormStderr(t *testing.T) {
	want := "start\npanic: runtime error: invalid memory address or nil pointer dereference\n[signal SIGSEGV: segmentation violation code=0x1 addr=0x0 pc=0x4b53b4]\n\ngoroutine 1 [running]:\nmain.main()\n\t/x/p.go:134 +0x174\n"
	got := "start\npanic: runtime error: invalid memory address or nil pointer dereference\n\ngoroutine 1 [running]:\nmain.main(...)\n\t/x/p.go:134 +0x12b4\n"
	if normStderr(want) != normStderr(got) {
		t.Errorf("same panic, different traceback: %q and %q", normStderr(want), normStderr(got))
	}
	if normStderr("a\npanic: x\n") == normStderr("a\npanic: y\n") {
		t.Error("different panic values compare equal")
	}
	if normStderr("only output\n") != "only output\n" {
		t.Error("stderr without a panic is changed")
	}
}

// Generated programs with every generator on type-check, and the ext3 statements and the
// final panic show up across the seeds.
func TestProgramsTypeCheck(t *testing.T) {
	n := 300
	if testing.Short() {
		n = 40
	}
	fset := token.NewFileSet()
	conf := gotypes.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	seen := map[string]bool{}
	for seed := int64(1); seed <= int64(n); seed++ {
		src := program(seed)
		f, err := parser.ParseFile(fset, "p.go", src, 0)
		if err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, src)
		}
		if _, err := conf.Check("main", fset, []*ast.File{f}, nil); err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, src)
		}
		for _, mark := range []string{"try(func()", "select {", "runtime.Goexit()", "gsum(xs)", "deferOrder(", "sh.(type)"} {
			if strings.Contains(src[strings.Index(src, "func main() {"):], mark) {
				seen[mark] = true
			}
		}
	}
	if len(seen) != 6 {
		t.Errorf("%d programs use only %v of the ext3 statements", n, seen)
	}
}

func TestParseModes(t *testing.T) {
	ms, err := parseModes("dev,O2,release,race")
	if err != nil || len(ms) != 4 || ms[1].args[1] != "2" || ms[3].args[0] != "-race" {
		t.Errorf("parseModes: %v %v", ms, err)
	}
	if _, err := parseModes("dev,O9"); err == nil {
		t.Error("an unknown mode is accepted")
	}
	if ms, _ := parseModes(""); len(ms) != 1 || ms[0].name != "" {
		t.Errorf("empty -modes: %v", ms)
	}
}

func TestBlockEnd(t *testing.T) {
	lines := strings.Split("func main() {\n\tx := 1\n\t{\n\t\ty := 2\n\tl3:\n\t\tfor {\n\t\t}\n\t}\n\tfmt.Println(try(func() {\n\t\tpanic(x)\n\t}))\n}", "\n")
	for i, want := range map[int]int{0: -1, 1: -1, 2: 7, 5: 6, 8: 10} {
		if got := blockEnd(lines, i); got != want {
			t.Errorf("blockEnd(%d) = %d, want %d", i, got, want)
		}
	}
}

// Under -interp a shrink keeps the side of the first failure: here dropping the line "b"
// still fails, but in the SSA, so the shrunk program must keep it. Without a side, any
// failure keeps a candidate.
func TestShrinkKeepsSide(t *testing.T) {
	src := "package main\n\nfunc main() {\n\ta()\n\tb()\n\tc()\n}\n"
	check := func(s string) string {
		switch {
		case strings.Contains(s, "a()") && strings.Contains(s, "b()"):
			return "lowering: release: stdout differs"
		case strings.Contains(s, "a()"):
			return "ssa or front end: release: stdout differs"
		}
		return ""
	}
	got := shrinkWith(src, check, sameSide("lowering: release: stdout differs"))
	if !strings.Contains(got, "b()") || strings.Contains(got, "c()") {
		t.Errorf("shrink with the lowering side:\n%s", got)
	}
	plain := func(s string) string {
		if strings.Contains(s, "a()") {
			return "stdout differs"
		}
		return ""
	}
	if got := shrinkWith(src, plain, sameSide("stdout differs")); strings.Contains(got, "b()") || !strings.Contains(got, "a()") {
		t.Errorf("shrink without a side:\n%s", got)
	}
	for why, want := range map[string]string{"lowering: x": "lowering", "ssa or front end: dev: y": "ssa or front end", "stdout differs": "", "": ""} {
		if s := sideOf(why); s != want {
			t.Errorf("sideOf(%q) = %q, want %q", why, s, want)
		}
	}
}

// -cause reads its switches from internal/envtab. An empty list would make every cause read
// "no default-on switch", so the test fails when the table yields none.
func TestDefaultOnSwitches(t *testing.T) {
	sw := defaultOnSwitches()
	if len(sw) == 0 {
		t.Fatal("internal/envtab lists no switch that is on by default")
	}
	for _, s := range sw {
		if !strings.HasPrefix(s, "MARMOT_") {
			t.Errorf("switch %q has no MARMOT_ prefix", s)
		}
	}
	for _, want := range []string{"MARMOT_DEADINIT", "MARMOT_MAPLIT_ALL", "MARMOT_KEEP_RECURSION"} {
		if !slices.Contains(sw, want) {
			t.Errorf("the switches lack %s: %v", want, sw)
		}
	}
	// Every entry that is on by default is tried, whatever its kind: a default-on entry that
	// -coverage skips has no program that shows what =0 changes. A new kind with an "on"
	// default fails here until defaultOnSwitches takes it or this test names why not.
	for _, v := range envtab.Table {
		if v.Default == "on" && !slices.Contains(sw, v.Name) {
			t.Errorf("%s is on by default but -coverage and -cause do not try it", v.Name)
		}
	}
}

// -interp programs type-check, import nothing but math and sync (the interpreter's standard
// library has no more that they need), and use the gen4 shapes across the seeds.
func TestInterpProgramsTypeCheck(t *testing.T) {
	old2, oldI := *flExt2, *flIntp
	*flExt2, *flIntp = false, true
	defer func() { *flExt2, *flIntp = old2, oldI }()
	n := 200
	if testing.Short() {
		n = 40
	}
	fset := token.NewFileSet()
	conf := gotypes.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	seen := map[string]bool{}
	for seed := int64(1); seed <= int64(n); seed++ {
		src := program(seed)
		f, err := parser.ParseFile(fset, "p.go", src, 0)
		if err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, src)
		}
		for _, im := range f.Imports {
			if p := strings.Trim(im.Path.Value, "\""); p != "math" && p != "sync" {
				t.Fatalf("seed %d imports %s", seed, p)
			}
		}
		if _, err := conf.Check("main", fset, []*ast.File{f}, nil); err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, src)
		}
		for _, mark := range []string{"tryi(func()", "select {", "gsum(xs)", "deferOrder(", "a.(type)", "mu.Lock()", "counter("} {
			if strings.Contains(src[strings.Index(src, "func main() {"):], mark) {
				seen[mark] = true
			}
		}
	}
	if len(seen) != 7 {
		t.Errorf("%d programs use only %v of the gen4 statements", n, seen)
	}
}

// The coverage table lists every switch with its count per mode, marks the counts where the
// control program changes, and names as blind spots the switches that change no program.
func TestCoverageTable(t *testing.T) {
	ms := []mode{{"", nil}, {"release", []string{"-release"}}}
	hits := map[string]map[string]int{"dev": {"MARMOT_A": 2}, "release": {"MARMOT_B": 1}}
	std := map[string]map[string]bool{"release": {"MARMOT_A": true}}
	used := map[string]int{"dev": 3, "release": 3}
	got := coverageTable([]string{"MARMOT_A", "MARMOT_B", "MARMOT_C"}, ms, hits, std, used)
	for _, want := range []string{"MARMOT_A                           2/3        0/3*", "MARMOT_B                           0/3        1/3 ", "blind spots: 1 of 3 switches change no program\n  MARMOT_C\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("the table lacks %q:\n%s", want, got)
		}
	}
}

// The control program keeps the imports and var lines of a generated program and has an empty
// main, and it type-checks.
func TestControlProgram(t *testing.T) {
	check := func(name string) {
		src := controlProgram(program(5))
		if strings.Count(src, "func ") != 1 || !strings.HasSuffix(src, "func main() {}\n") || !strings.Contains(src, "import (") {
			t.Fatalf("%s: control program:\n%s", name, src)
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "c.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		conf := gotypes.Config{Importer: importer.ForCompiler(fset, "source", nil)}
		if _, err := conf.Check("main", fset, []*ast.File{f}, nil); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, src)
		}
	}
	check("default")
	old2, oldI := *flExt2, *flIntp
	*flExt2, *flIntp = false, true
	defer func() { *flExt2, *flIntp = old2, oldI }()
	check("interp")
}

// Every line of coverage_allow.txt names a default-on switch and gives a reason, and the check
// fails only for a blind switch that the file does not list. A listed switch that changes a
// program gets a note, also in a run that passes.
func TestCoverageAllow(t *testing.T) {
	allow, err := coverageAllow("coverage_allow.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(allow) == 0 {
		t.Fatal("coverage_allow.txt lists no switch")
	}
	hits := map[string]map[string]int{"dev": {"MARMOT_DEADINIT": 3}}
	if bad, failed := coverageCheck([]string{"MARMOT_DEADINIT", "MARMOT_GPU_METAL"}, hits, allow); failed || bad != nil {
		t.Errorf("a hit switch and a listed blind switch fail: %v", bad)
	}
	bad, failed := coverageCheck([]string{"MARMOT_DEADINIT"}, map[string]map[string]int{}, allow)
	if !failed || len(bad) != 1 || !strings.Contains(bad[0], "FAIL coverage: MARMOT_DEADINIT") {
		t.Errorf("a blind switch that the file does not list passes: %v", bad)
	}
	bad, failed = coverageCheck([]string{"MARMOT_GPU_METAL"}, map[string]map[string]int{"dev": {"MARMOT_GPU_METAL": 1}}, allow)
	if failed || len(bad) != 1 || !strings.Contains(bad[0], "note coverage: MARMOT_GPU_METAL changes 1 programs") {
		t.Errorf("a listed switch that changes a program gets no note in a passing run: %v", bad)
	}
}
