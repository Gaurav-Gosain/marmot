// Command fuzz is a differential fuzzer: it generates random valid integer and control flow
// programs, runs them with stock Go and with marmot, and reports any difference in stdout,
// stderr (up to the first panic line) or exit status. A failing program is shrunk by removing
// lines that preserve the same failure in the same mode. The original is saved as
// fail_seedN.orig.go. Later failures use fail_seedN_1, fail_seedN_2 and so on.
// A failure that does not repeat in three runs is left intact.
//
// Run from the repo root: go run ./tests/fuzz -n 200 -seed 1
//
// -modes dev,O2,release,race builds each program once per mode and compares every run with
// the one stock Go build. Runs see no GODEBUG setting, so both sides use their defaults.
// -modes dev-edit compares both compilers on the original program and after each edit.
// The first edit adds an init function. The second adds a new library instance.
// It rebuilds the last version unchanged to check the optimized importer.
// It waits for tier 1 between builds and runs one seed at a time.
// -ext3 (on by default; off reproduces seeds of older runs) adds defers, panics and recover,
// closures, interfaces, generics, select and Goexit (gen3.go).
//
// -lang adds language constructs such as range over functions. It limits int and uint
// literals to 32 bits and skips the intentional unrecovered panic at the end of main.
//
// -interp also runs each program with the go/ssa interpreter (tests/fuzz/interp) on the SSA
// that marmot reads. An unavailable comparison fails the run and leaves the side unknown.
// A completed comparison names the side of a difference: "lowering" when the interpreter
// agrees with stock Go (the bug is in marmot's code generation), "ssa or front end" when it
// does not (the SSA itself, or the code both share). A difference of the interpreter alone is
// never a failure: it is reported, and tests/fuzz/interp_known.txt lists the known limits of
// the interpreter. The programs of -interp import only math and sync, so -ext2 is off, -ext3
// uses the shapes of gen4.go, and floats print as their bits (the interpreter prints floats
// with %v).
//
// After a difference, -cause (on by default) rebuilds the shrunk program once with each
// switch that is on by default (internal/envtab) set to 0, and for a -release difference
// once at -O 2. The FAIL line names the switches whose =0 makes the program pass. -file
// checks one saved program, such as a fail_seedN.go.
package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"debug/elf"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/envtab"
)

var (
	flN     = flag.Int("n", 100, "number of programs")
	flSeed  = flag.Int64("seed", 1, "first seed; program i uses seed+i")
	flJ     = flag.Int("j", 4, "parallel jobs")
	flO     = flag.String("O", "", "marmot -O level")
	flKeep  = flag.Bool("keep", false, "keep all generated programs under .work/fuzz")
	flShr   = flag.Bool("shrink", true, "shrink failing programs")
	flLimit = flag.Int("shrink-checks", 200, "maximum candidate checks per failure")
	flTime  = flag.Duration("shrink-time", 5*time.Minute, "time limit for candidate checks per failure")
	flExt2  = flag.Bool("ext2", true, "also generate loops over slices, structs, fmt verbs, json round trips, sorts and struct-keyed maps")
	flMem   = flag.Bool("mem", true, "include append chains, retained slices and tree builders that hunt use-after-free")
	flStr   = flag.Bool("stress", false, "build and run with MARMOT_GCSTRESS=1")
	flRel   = flag.Bool("release", false, "build with marmot -release")
	flRoot  = flag.String("root", "", "MARMOT_ROOT to use (a snapshot made by tests/snapshot.sh); default is the live tree")
	flGen   = flag.Int64("print", 0, "print the program for this seed and exit")
	flExt   = flag.Bool("ext", true, "also generate maps, strings, floats and goroutines")
	flExt3  = flag.Bool("ext3", true, "with -ext2: also generate defers, panics and recover, closures, interfaces, generics, select and Goexit (with -interp: the shapes of gen4.go)")
	flLang  = flag.Bool("lang", false, "also test evaluation order, captured values, generics, library callbacks, iterators, aliasing and numeric boundaries")
	flMode  = flag.String("modes", "", "compare dev, dev-edit, O2, release or race with stock Go. Separate modes with commas. Use dev-edit to test edits and an unchanged rebuild in a temporary module. The default uses -O and -release.")
	flCause = flag.Bool("cause", true, "after a difference, rebuild with each default-on switch set to 0 (internal/envtab) and name the switches that make it pass")
	flCov   = flag.Int("coverage", 0, "build this many programs with each default-on switch or Config entry set to 0 and print the ones that change no program")
	flCovSw = flag.String("coverage-switches", "", "with -coverage: only these switches (a comma list; default: every default-on switch)")
	flFile  = flag.String("file", "", "check this program instead of generated ones (-n and -seed are ignored)")
	flIntp  = flag.Bool("interp", false, "also run each program with the go/ssa interpreter and name the side of each difference (turns -ext2 off)")
)

type ivar struct {
	name string
	typ  string
	bits int
	sign bool
}

var types = []ivar{
	{"", "int8", 8, true}, {"", "int16", 16, true}, {"", "int32", 32, true}, {"", "int64", 64, true},
	{"", "uint8", 8, false}, {"", "uint16", 16, false}, {"", "uint32", 32, false}, {"", "uint64", 64, false},
	{"", "int", 64, true}, {"", "uint", 64, false},
}

type gen struct {
	jtypes []jtype
	decls  []string
	nrm    int // result mix functions rm0, rm1, ... (genDecls)
	r      *rand.Rand
	vars   []ivar
	lines  []string
	ind    int
	depth  int
}

func (g *gen) emit(f string, a ...any) {
	g.lines = append(g.lines, strings.Repeat("\t", g.ind)+fmt.Sprintf(f, a...))
}

// lit returns a literal that fits type t.
func (g *gen) lit(t ivar) string {
	switch g.r.Intn(4) {
	case 0:
		return fmt.Sprint(g.r.Intn(10))
	case 1:
		if t.sign {
			return fmt.Sprint(-g.r.Intn(100))
		}
		return fmt.Sprint(g.r.Intn(100))
	}
	if *flLang && (t.typ == "int" || t.typ == "uint") {
		t.bits = 32
	}
	u := g.r.Uint64()
	if t.sign {
		return fmt.Sprint(int64(u) >> uint(64-t.bits))
	}
	return fmt.Sprint(u >> uint(64-t.bits))
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (g *gen) ofType(t ivar) ivar {
	var c []ivar
	for _, v := range g.vars {
		if v.typ == t.typ {
			c = append(c, v)
		}
	}
	if len(c) == 0 {
		return ivar{}
	}
	return c[g.r.Intn(len(c))]
}

// expr returns an expression of type t.
func (g *gen) expr(t ivar, d int) string {
	if d <= 0 || g.r.Intn(4) == 0 {
		if v := g.ofType(t); v.name != "" && g.r.Intn(3) != 0 {
			return v.name
		}
		if g.r.Intn(3) == 0 {
			// Conversion from another variable.
			o := g.vars[g.r.Intn(len(g.vars))]
			return fmt.Sprintf("%s(%s)", t.typ, o.name)
		}
		return fmt.Sprintf("(z_%s + %s)", t.typ, g.lit(t))
	}
	a, b := g.expr(t, d-1), g.expr(t, d-1)
	switch g.r.Intn(12) {
	case 0:
		return fmt.Sprintf("(%s + %s)", a, b)
	case 1:
		return fmt.Sprintf("(%s - %s)", a, b)
	case 2:
		return fmt.Sprintf("(%s * %s)", a, b)
	case 3:
		return fmt.Sprintf("(%s / (%s | 1))", a, b)
	case 4:
		return fmt.Sprintf("(%s %% (%s | 1))", a, b)
	case 5:
		return fmt.Sprintf("(%s & %s)", a, b)
	case 6:
		return fmt.Sprintf("(%s | %s)", a, b)
	case 7:
		return fmt.Sprintf("(%s ^ %s)", a, b)
	case 8:
		return fmt.Sprintf("(%s &^ %s)", a, b)
	case 9:
		return fmt.Sprintf("(%s << (uint(%s) %% %d))", a, g.anyVar(), t.bits+3)
	case 10:
		return fmt.Sprintf("(%s >> (uint(%s) %% %d))", a, g.anyVar(), t.bits+3)
	}
	return fmt.Sprintf("(-%s)", a)
}

func (g *gen) anyVar() string { return g.vars[g.r.Intn(len(g.vars))].name }

func (g *gen) cond() string {
	t := g.vars[g.r.Intn(len(g.vars))]
	ops := []string{"<", "<=", ">", ">=", "==", "!="}
	c := fmt.Sprintf("%s %s %s", g.expr(t, 1), ops[g.r.Intn(len(ops))], g.expr(t, 1))
	if g.r.Intn(4) == 0 {
		t2 := g.vars[g.r.Intn(len(g.vars))]
		c += fmt.Sprintf(" && %s != %s", t2.name, g.expr(t2, 1))
	}
	return c
}

// extStmt emits a statement over the map m, string s, float f or a goroutine fan-out.
func (g *gen) extStmt() {
	v := g.vars[g.r.Intn(len(g.vars))]
	for v.name[0] != 'v' {
		v = g.vars[g.r.Intn(len(g.vars))]
	}
	switch g.r.Intn(11) {
	case 9:
		// One value converted to two integer types in one statement, so in
		// one block: a code generator that shares equal operations (CSE)
		// must keep the results apart.
		o := g.anyVar()
		t1, t2 := types[g.r.Intn(len(types))], types[g.r.Intn(len(types))]
		g.emit("%s += %s(%s(%s)) ^ %s(%s(%s))", v.name, v.typ, t1.typ, o, v.typ, t2.typ, o)
	case 10:
		// The same with float32 and float64 results.
		o := g.anyVar()
		g.emit("f = f/2 + float64(float32(%s)) - float64(%s) + float64(float32(f))", o, o)
	case 0:
		g.emit("m[int(%s)%%8] += int(%s)", g.expr(v, 2), g.anyVar())
	case 1:
		g.emit("delete(m, int(%s)%%8)", g.anyVar())
	case 2:
		g.emit("s += string(rune('a' + uint(%s)%%26))", g.expr(v, 2))
	case 3:
		g.emit("if len(s) > 3 {")
		g.emit("\ts = s[len(s)/3:]")
		g.emit("}")
	case 4:
		g.emit("f = float64(f*1.25) + float64(%s)", g.expr(v, 2))
	case 5:
		g.emit("f = float64(f/3) - float64(%s)", g.anyVar())
	case 6:
		g.emit("%s += %s(len(s)) + %s(len(m))", v.name, v.typ, v.typ)
	case 7:
		g.emit("for k := 0; k < 8; k++ {")
		g.emit("\t%s ^= %s(m[k]) + %s(k)", v.name, v.typ, v.typ)
		g.emit("}")
	default:
		k := 2 + g.r.Intn(4)
		g.emit("{")
		g.emit("\tres := make([]%s, %d)", v.typ, k)
		g.emit("\tdone := make(chan bool)")
		g.emit("\tfor w := 0; w < %d; w++ {", k)
		g.emit("\t\tgo func() {")
		g.emit("\t\t\tres[w] = %s + %s(w)", g.expr(v, 2), v.typ)
		g.emit("\t\t\tdone <- true")
		g.emit("\t\t}()")
		g.emit("\t}")
		g.emit("\tfor w := 0; w < %d; w++ {", k)
		g.emit("\t\t<-done")
		g.emit("\t}")
		g.emit("\tfor w := range res {")
		g.emit("\t\t%s += res[w]", v.name)
		g.emit("\t}")
		g.emit("}")
	}
}

func (g *gen) stmt() {
	if *flExt3 && *flExt2 && g.depth == 0 && g.r.Intn(4) == 0 {
		g.ext3Stmt()
		return
	}
	if *flExt3 && *flIntp && g.depth == 0 && g.r.Intn(4) == 0 {
		g.extiStmt() // gen4.go
		return
	}
	if *flExt2 && g.depth == 0 && g.r.Intn(3) == 0 {
		g.ext2Stmt()
		return
	}
	if *flExt && g.r.Intn(4) == 0 {
		g.extStmt()
		return
	}
	switch k := g.r.Intn(10); {
	case k < 5 || g.depth >= 3:
		v := g.vars[g.r.Intn(len(g.vars))]
		for v.name[0] != 'v' { // loop counters are read only, otherwise a loop may never end
			v = g.vars[g.r.Intn(len(g.vars))]
		}
		ops := []string{"=", "+=", "-=", "*=", "^=", "|=", "&="}
		g.emit("%s %s %s", v.name, ops[g.r.Intn(len(ops))], g.expr(v, 3))
	case k < 7:
		g.emit("if %s {", g.cond())
		g.block(1 + g.r.Intn(3))
		if g.r.Intn(2) == 0 {
			g.emit("} else {")
			g.block(1 + g.r.Intn(3))
		}
		g.emit("}")
	case k < 9:
		i := fmt.Sprintf("i%d", len(g.lines))
		g.emit("for %s := 0; %s < %d; %s++ {", i, i, 1+g.r.Intn(8), i)
		g.vars = append(g.vars, ivar{i, "int", 64, true})
		g.block(1 + g.r.Intn(3))
		g.vars = g.vars[:len(g.vars)-1]
		g.emit("}")
	default:
		v := g.vars[g.r.Intn(len(g.vars))]
		g.emit("switch %s %% 4 {", g.expr(v, 1))
		for c := 0; c < 2; c++ {
			g.emit("case %d:", c)
			g.block(1)
		}
		g.emit("default:")
		g.block(1)
		g.emit("}")
	}
}

func (g *gen) block(n int) {
	g.ind++
	g.depth++
	for i := 0; i < n; i++ {
		g.stmt()
	}
	g.depth--
	g.ind--
}

func program(seed int64) string {
	g := &gen{r: rand.New(rand.NewSource(seed))}
	lib := langLibraries[uint64(seed)%uint64(len(langLibraries))]
	if *flExt2 {
		g.genDecls()
		g.emit("package main")
		g.emit("")
		g.emit("import (")
		imports := []string{"cmp", "encoding/json", "fmt", "slices", "sort", "strings"}
		if *flExt3 {
			imports = append(imports, ext3Imports...)
		}
		if *flLang {
			imports = append(imports, "runtime")
			if lib.pkg != "" {
				imports = append(imports, lib.pkg)
			}
			if lib.pkg == "sync/atomic" {
				imports = append(imports, "sync")
			}
		}
		slices.Sort(imports)
		imports = slices.Compact(imports)
		for _, im := range imports {
			g.emit("\t%q", im)
		}
		g.emit(")")
		g.emit("")
		g.emit("var _ = cmp.Compare[int]")
		g.emit("var _ = json.Marshal")
		g.emit("var _ = fmt.Sprint")
		g.emit("var _ = slices.Sort[[]int]")
		g.emit("var _ = sort.Ints")
		g.emit("var _ strings.Builder")
		if *flExt3 {
			for _, u := range ext3Uses {
				g.emit("%s", u)
			}
			g.emit("")
			g.lines = append(g.lines, strings.Split(strings.TrimRight(ext3Decls, "\n"), "\n")...)
		}
		g.emit("")
		for _, d := range g.decls {
			g.lines = append(g.lines, strings.TrimRight(d, "\n"))
		}
		g.emit("")
	} else {
		g.emit("package main")
		g.emit("")
		if *flIntp {
			var im []string
			if *flExt {
				im = append(im, "math")
			}
			if *flExt3 {
				im = append(im, "sync")
			}
			if len(im) > 0 {
				g.emit("import (")
				for _, x := range im {
					g.emit("\t%q", x)
				}
				g.emit(")")
				g.emit("")
			}
			if *flExt {
				g.emit("var _ = math.Float64bits")
			}
			if *flExt3 {
				g.emit("var _ sync.Mutex")
				g.emit("")
				g.lines = append(g.lines, strings.Split(strings.TrimRight(extiDecls, "\n"), "\n")...)
				g.emit("")
			}
		}
	}
	for _, t := range types {
		g.emit("var z_%s %s", t.typ, t.typ)
	}
	g.emit("")
	var dataReads []string
	if *flExt3 {
		dataReads = g.dataDecls()                        // gen5.go
		dataReads = append(dataReads, g.shapeDecls()...) // gen6.go
		if *flExt2 {
			dataReads = append(dataReads, g.recDecls()...) // gen7.go: needs runtime (ext3Imports)
		}
	}
	if *flLang {
		g.langRange()
		g.langDispatch()
		g.langArrays()
		g.langString()
		g.langNumbers()
		g.langUnwind()
		g.langAlias()
		g.langPromoted()
		g.langLoopCells()
		g.langOrder()
		g.langCompare()
		g.langOverlap()
		g.langSelect()
		g.langDivision()
		g.langNaN()
		if *flExt2 {
			g.langLibrary(seed, lib.body)
		}
	}
	g.emit("func main() {")
	g.ind = 1
	nv := 4 + g.r.Intn(5)
	for i := 0; i < nv; i++ {
		t := types[g.r.Intn(len(types))]
		t.name = fmt.Sprintf("v%d", i)
		g.emit("var %s %s = %s", t.name, t.typ, g.lit(t))
		g.emit("_ = %s", t.name)
		g.vars = append(g.vars, t)
	}
	for _, r := range dataReads {
		g.emit("%s", r)
	}
	if *flExt {
		g.emit("m := map[int]int{}")
		g.emit("_ = m")
		g.emit(`s := ""`)
		g.emit("_ = s")
		g.emit("f := 1.0")
		g.emit("_ = f")
	}
	n := 8 + g.r.Intn(12)
	for i := 0; i < n; i++ {
		g.stmt()
		if g.r.Intn(5) == 0 {
			g.emit("println(%s)", g.anyVar())
		}
	}
	if *flLang {
		g.langCalls()
		if *flExt2 {
			g.emit(`println("lang-library", langLibrary(int64(%s)))`, g.anyVar())
		}
	}
	for _, v := range g.vars {
		g.emit("println(%s)", v.name)
	}
	if *flExt {
		g.emit("for k := 0; k < 8; k++ {")
		g.emit("\tprintln(k, m[k])")
		g.emit("}")
		if *flIntp {
			g.emit("println(len(m), s, len(s), math.Float64bits(f))")
		} else {
			g.emit("println(len(m), s, len(s), f)")
		}
	}
	if !*flLang && *flExt3 && *flExt2 && g.r.Intn(8) == 0 {
		g.ext3Final()
	}
	g.ind = 0
	g.emit("}")
	return strings.Join(g.lines, "\n") + "\n"
}

type outcome struct {
	stdout, stderr string
	code           int  // negative signal number if killed by a signal
	ok             bool // built and ran to an exit
}

func sh(timeout time.Duration, dir string, env []string, name string, args ...string) (outcome, string) {
	return shContext(context.Background(), timeout, dir, env, name, args...)
}

func shContext(parent context.Context, timeout time.Duration, dir string, env []string, name string, args ...string) (outcome, string) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	// No GODEBUG from the caller: both toolchains run with their defaults.
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GODEBUG=") }), env...)
	cmd.WaitDelay = time.Second
	killGroupOnCancel(cmd)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	o := outcome{stdout: so.String(), stderr: se.String()}
	if ctx.Err() != nil {
		return o, "timeout"
	}
	if ee, ok := err.(*exec.ExitError); ok {
		o.code = ee.ExitCode()
		// ExitCode returns -1 for every signal. Keep signal deaths apart
		// from one another and from all ordinary exit codes.
		if status, ok := ee.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			o.code = -int(status.Signal())
		}
	} else if err != nil {
		return o, err.Error()
	}
	o.ok = true
	return o, ""
}

type runner struct {
	root, mroot, work, marmot string
	interp, std               string        // -interp: the interpreter binary and its standard library
	interpTimeout             time.Duration // zero uses the default
	mu                        sync.Mutex
	n                         int
	goFails                   int // programs that stock Go does not build (a generator bug)
	refFails                  int // programs whose stock Go run timed out or did not start
}

// interpResult is the interpreter's run of a program under -interp: why it differs from
// stock Go ("" when it agrees) and the text for a log.
type interpResult struct {
	ran          bool   // the interpreter completed a comparison
	unavailable  string // the process timed out or failed to start
	load         bool   // the interpreter did not load the program (exit 2, "interp: ...")
	why, detail  string
	stdout, errs string
}

// runInterp runs file with the interpreter and compares the run with want.
func (rn *runner) runInterp(ctx context.Context, dir, file string, want outcome) interpResult {
	got, bad := shContext(ctx, cmp.Or(rn.interpTimeout, time.Minute), dir, nil, rn.interp, "-std", rn.std, file)
	r := interpResult{ran: true, stdout: got.stdout, errs: got.stderr}
	r.detail = fmt.Sprintf("== interp run: exit %d %s\n-- stdout\n%s-- stderr\n%s", got.code, bad, got.stdout, got.stderr)
	switch {
	case bad != "":
		r.ran = false
		r.unavailable = bad
	case got.code == 2 && strings.HasPrefix(got.stderr, "interp: "):
		// A broken interpreter, not a limit of it: every program would differ.
		r.ran = false
		r.load = true
		r.why = "load: " + firstLine(got.stderr)
	case got.code != want.code:
		r.why = fmt.Sprintf("exit %d, want %d: %s", got.code, want.code, firstLine(got.stderr))
	case got.stdout != want.stdout:
		r.why = "stdout differs: " + diffLine(want.stdout, got.stdout)
	case normStderr(got.stderr) != normStderr(want.stderr):
		r.why = "stderr differs: " + diffLine(normStderr(want.stderr), normStderr(got.stderr))
	}
	return r
}

// mode is one marmot build of a program: its name in -modes and its build flags.
type mode struct {
	name string
	args []string
}

// parseModes returns the builds -modes names, or the single build of -O and -release.
func parseModes(s string) ([]mode, error) {
	if s == "" {
		var a []string
		if *flRel {
			a = append(a, "-release")
		}
		if *flO != "" {
			a = append(a, "-O", *flO)
		}
		return []mode{{"", a}}, nil
	}
	var ms []mode
	for _, m := range strings.Split(s, ",") {
		switch m {
		case "dev":
			ms = append(ms, mode{m, nil})
		case "dev-edit":
			ms = append(ms, mode{m, []string{"-buildvcs=false"}})
		case "O2":
			ms = append(ms, mode{m, []string{"-O", "2"}})
		case "release":
			ms = append(ms, mode{m, []string{"-release"}})
		case "race":
			ms = append(ms, mode{m, []string{"-race"}})
		default:
			return nil, fmt.Errorf("unknown mode %q (dev, dev-edit, O2, release, race)", m)
		}
	}
	return ms, nil
}

// check returns the first marmot difference and any interpreter result.
// A failed reference build or run leaves the failure identity empty.
func (rn *runner) check(ctx context.Context, src string, ms []mode) comparison {
	rn.mu.Lock()
	rn.n++
	id := rn.n
	rn.mu.Unlock()
	dir := filepath.Join(rn.work, fmt.Sprint("t", id))
	os.MkdirAll(dir, 0o755)
	defer os.RemoveAll(dir)
	return rn.checkVersions(ctx, dir, src, ms)
}

// instanceEdit adds a new type even to a reduced program with no imports.
// Keep the old source lines intact so the edit need not invalidate every
// source position. The new init prints a value read through the instance.
func instanceEdit(src string) string {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "p.go", src, parser.ImportsOnly)
	if err != nil {
		return src // The reference build reports malformed input.
	}
	pkg := "tier1slices"
	for _, spec := range file.Imports {
		if spec.Path.Value == `"slices"` && spec.Name == nil {
			pkg = "slices"
		}
	}
	if pkg != "slices" {
		i := set.PositionFor(file.Name.End(), false).Offset
		src = src[:i] + `; import tier1slices "slices"` + src[i:]
	}
	return src + `
func init() {
	type tier1Record struct { n int; p *int }
	x := 37
	s := []tier1Record{{1, &x}, {2, &x}}
	` + pkg + `.Reverse(s)
	println("tier1 instance", s[0].n + *s[1].p)
}
`
}

func devEditIndex(ms []mode) int {
	return slices.IndexFunc(ms, func(m mode) bool { return m.name == "dev-edit" })
}

// Use a package argument for dev-edit. Named files have no package key,
// so they cannot exercise the tier 1 import of a paired instance part.
// Keep binaries out of the source directory used by the build cache.
func (rn *runner) checkVersions(ctx context.Context, dir, src string, ms []mode, extra ...string) comparison {
	i := devEditIndex(ms)
	if i < 0 {
		return rn.checkSource(ctx, dir, src, ms, true, extra...)
	}
	pkg := filepath.Join(dir, "src")
	// Each -cause trial reuses dir. Discard all generated sources from
	// the previous trial, even when it stopped at an intermediate edit.
	if err := os.RemoveAll(pkg); err != nil {
		return rn.sourceError(err)
	}
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		return rn.sourceError(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "go.mod"), []byte("module example.org/fuzz\n\ngo 1.27\n"), 0o644); err != nil {
		return rn.sourceError(err)
	}
	first := rn.checkSource(ctx, dir, src, ms, true, extra...)
	if first.differs() || first.detail != "" || ctx.Err() != nil {
		return first
	}
	edited := src + "\nfunc init() { println(\"tier1 edit\") }\n"
	final := instanceEdit(edited)
	type version struct{ name, src, helper string }
	steps := []version{{"init edit", edited, ""}, {"instance edit", final, ""}}
	if os.Getenv("MARMOT_USER_PART") == "1" {
		// Add the library after the first build. Other modes in a mixed
		// run still use the single source file outside the module.
		const use = `package main
import "example.org/fuzz/helper"
func init() { println("tier1 helper", helper.Run(9)) }
`
		const helper = `package helper
import "runtime"
func Run(x int) int { return value(x) }
//go:noinline
func value(x int) int {
	_, _, line, _ := runtime.Caller(0)
	return x + line
}
`
		if err := os.MkdirAll(filepath.Join(pkg, "helper"), 0755); err != nil {
			return rn.sourceError(err)
		}
		if err := os.WriteFile(filepath.Join(pkg, "use.go"), []byte(use), 0644); err != nil {
			return rn.sourceError(err)
		}
		steps[0].helper = helper
		changed := strings.Replace(helper, "x + line", "x - line", 1)
		final = "\n" + final
		steps = append(steps, version{"helper edit", steps[1].src, changed}, version{"line edit", final, "\n" + changed})
	}
	steps = append(steps, version{"unchanged rebuild", final, ""})
	for _, step := range steps {
		if step.helper != "" {
			if err := os.WriteFile(filepath.Join(pkg, "helper", "helper.go"), []byte(step.helper), 0644); err != nil {
				return rn.sourceError(err)
			}
		}
		// Only the original seed is a single-file interpreter input.
		// The edits use a second initializer and packages outside its library.
		next := rn.checkSource(ctx, dir, step.src, ms[i:i+1], false, extra...)
		if next.differs() {
			next.id.edit = step.name
			next.why = "after " + step.name + ": " + next.why
			return next
		}
		if next.detail != "" || ctx.Err() != nil {
			return next
		}
	}
	return first
}

func (rn *runner) sourceError(err error) comparison {
	rn.mu.Lock()
	rn.goFails++
	rn.mu.Unlock()
	return comparison{detail: err.Error()}
}

func (rn *runner) checkSource(ctx context.Context, dir, src string, ms []mode, interpret bool, extra ...string) comparison {
	file := filepath.Join(dir, "p.go")
	root, args := rn.root, []string{"build", "-o", filepath.Join(dir, "ref")}
	var env []string
	if devEditIndex(ms) >= 0 {
		// The temporary module has no VCS history of its own.
		root = filepath.Join(dir, "src")
		args = append(args, "-buildvcs=false", ".")
		file = filepath.Join(root, "p.go")
		env = []string{"GOWORK=off"}
	} else {
		args = append(args, file)
	}
	// Rewriting identical bytes could change the timestamp and mask an
	// executable cache hit on the unchanged rebuild.
	if old, err := os.ReadFile(file); err != nil || string(old) != src {
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			return rn.sourceError(err)
		}
	}
	ref, bad := shContext(ctx, 2*time.Minute, root, env, "go", args...)
	if ctx.Err() != nil {
		return comparison{}
	}
	if bad != "" || ref.code != 0 {
		rn.mu.Lock()
		rn.goFails++
		rn.mu.Unlock()
		return comparison{detail: "Stock Go could not build the program."}
	}
	want, bad := shContext(ctx, 10*time.Second, dir, nil, filepath.Join(dir, "ref"))
	if ctx.Err() != nil {
		return comparison{}
	}
	if bad != "" {
		// The program was not compared: count it, so the run cannot pass on fewer programs.
		rn.mu.Lock()
		rn.refFails++
		rn.mu.Unlock()
		return comparison{detail: "Stock Go could not run the program. " + bad}
	}
	var ir interpResult
	if interpret && rn.interp != "" {
		ir = rn.runInterp(ctx, dir, file, want)
	}
	for _, m := range ms {
		c := rn.checkMode(ctx, dir, file, src, m, want, extra...)
		if c.differs() {
			return c.inMode(m, ir)
		}
	}
	return comparison{ir: ir}
}

func (m mode) String() string {
	if m.name != "" {
		return m.name
	}
	return cmp.Or(strings.Join(m.args, " "), "dev")
}

func (rn *runner) buildEnv(m mode) []string {
	env := []string{"MARMOT_ROOT=" + rn.mroot, "MARMOT_CACHE_MAX_MB=512"}
	if m.name == "dev-edit" {
		return append(append(env, "MARMOT_TIER1=sync", "GOWORK=off"), stressEnv()...)
	}
	return append(append(env, tier1Off()...), stressEnv()...)
}

// checkMode builds file with marmot in mode m, runs it and compares the run with want.
func (rn *runner) checkMode(ctx context.Context, dir, file, src string, m mode, want outcome, extra ...string) comparison {
	exe := filepath.Join(dir, "got")
	if m.name != "" {
		exe += "-" + m.name
	}
	root, arg := rn.root, file
	if m.name == "dev-edit" {
		root, arg = filepath.Dir(file), "."
	}
	args := append(append([]string{"build", "-o", exe}, m.args...), arg)
	env := append(rn.buildEnv(m), extra...)
	b, bad := shContext(ctx, 2*time.Minute, root, env, rn.marmot, args...)
	build := fmt.Sprintf("marmot %s\nenv %s\nexit %d %s\n%s%s", strings.Join(args, " "), strings.Join(env, " "), b.code, bad, b.stdout, b.stderr)
	if bad != "" || b.code != 0 {
		c := buildFailure(b, bad)
		c.detail = build
		return c
	}
	got, bad := shContext(ctx, 10*time.Second, dir, append(stressEnv(), extra...), exe)
	c := runDifferenceAt(want, got, bad, src)
	if c.differs() {
		c.detail = fmt.Sprintf("%s\n== go run: exit %d\n-- stdout\n%s-- stderr\n%s\n== marmot run: exit %d %s\n-- stdout\n%s-- stderr\n%s",
			build, want.code, want.stdout, want.stderr, got.code, bad, got.stdout, got.stderr)
	}
	return c
}

// Record tool versions only for failing seeds. Limit inherited settings to
// compiler and runtime options, not the caller's entire environment.
func (rn *runner) metadata(m mode) string {
	var b strings.Builder
	fmt.Fprintf(&b, "generator -ext=%t -ext2=%t -ext3=%t -mem=%t -interp=%t -stress=%t -lang=%t\n",
		*flExt, *flExt2, *flExt3, *flMem, *flIntp, *flStr, *flLang)
	if *flFile != "" {
		fmt.Fprintf(&b, "input %q\n", *flFile)
	}
	fmt.Fprintf(&b, "mode %s\n", m)
	for _, tool := range []string{rn.marmot, "go"} {
		o, bad := sh(10*time.Second, rn.root, nil, tool, "version")
		if bad != "" || o.code != 0 || o.stdout == "" {
			fmt.Fprintf(&b, "%s version unavailable (exit %d) %s\n", filepath.Base(tool), o.code, firstLine(bad+o.stderr))
		} else {
			fmt.Fprintln(&b, firstLine(o.stdout))
		}
	}
	b.WriteString("environment (GODEBUG unset)\n")
	names := []string{"GOOS", "GOARCH", "GOFLAGS", "GOCACHE", "GOMAXPROCS", "GOMEMLIMIT", "GOGC", "GOEXPERIMENT", "CGO_ENABLED"}
	for _, v := range envtab.Table {
		names = append(names, v.Name)
	}
	for _, name := range names {
		if value, ok := os.LookupEnv(name); ok {
			fmt.Fprintf(&b, "%s=%q\n", name, value)
		}
	}
	fmt.Fprintf(&b, "build overrides %q\nrun overrides %q\n", rn.buildEnv(m), stressEnv())
	return b.String()
}

// Save the source before doing any reduction. Exclusive creation claims the
// entire stem for this run. Skip incomplete sets left by earlier runs too.
func saveSeed(stem, suffix, src string, companions ...string) (string, error) {
next:
	for i := 0; ; i++ {
		base := stem
		if i > 0 {
			base = fmt.Sprintf("%s_%d", stem, i)
		}
		for _, ext := range companions {
			if _, err := os.Lstat(base + ext); err == nil {
				continue next
			} else if !os.IsNotExist(err) {
				return "", err
			}
		}
		file, err := os.OpenFile(base+suffix, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, writeErr := file.WriteString(src)
		if err := cmp.Or(writeErr, file.Close()); err != nil {
			os.Remove(file.Name())
			return "", err
		}
		return base, nil
	}
}

// failLogMax caps a failure log: a build that prints without end must not
// fill the disk.
const failLogMax = 64 << 10

// Put the reproduction settings before potentially long output so they
// survive truncation. The second section records the final replay.
func failLog(seed int64, metadata string, first, replay comparison) []byte {
	var s strings.Builder
	fmt.Fprintf(&s, "%sseed %d: %s\n== build and runs\n%s\n", metadata+replay.shrinkLog, seed, first.why, first.detail)
	if replay.why != "" || replay.detail != "" {
		fmt.Fprintf(&s, "\n== shrunk program: %s\n%s\n", replay.why, replay.detail)
	}
	out := s.String()
	if len(out) > failLogMax {
		const note = "\n[cut: the log is longer than 64 KB]\n"
		out = out[:failLogMax-len(note)] + note
	}
	return []byte(out)
}

// normStderr keeps stderr up to and including the first panic or fatal
// error line, as tests/conform does: the traceback after it holds
// addresses and frame details that differ between the toolchains.
func normStderr(s string) string {
	var b strings.Builder
	for _, l := range strings.SplitAfter(s, "\n") {
		b.WriteString(l)
		if strings.HasPrefix(l, "panic: ") || strings.HasPrefix(l, "fatal error: ") {
			if !strings.HasSuffix(l, "\n") {
				b.WriteString("\n")
			}
			break
		}
	}
	return b.String()
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

func differingLine(want, got string) (int, string, string) {
	for n := 1; ; n++ {
		w, wr, wn := strings.Cut(want, "\n")
		g, gr, gn := strings.Cut(got, "\n")
		if w != g {
			return n, w, g
		}
		if wn != gn || !wn {
			// Distinguish a missing final newline from an empty line.
			return n, want[:len(want)-len(wr)], got[:len(got)-len(gr)]
		}
		want, got = wr, gr
	}
}

func describeLine(n int, want, got string) string {
	return fmt.Sprintf("line %d want %q got %q", n, want, got)
}

func diffLine(want, got string) string {
	return describeLine(differingLine(want, got))
}

// blockEnd returns the last line of the block that line i opens: i ends in "{" and the
// block ends at the next line with the same indentation that starts with "}". It returns -1
// when line i opens no block, and for func main, which the shrinker keeps.
func blockEnd(lines []string, i int) int {
	l := lines[i]
	t := strings.TrimSpace(l)
	if !strings.HasSuffix(t, "{") || t == "func main() {" {
		return -1
	}
	ind := l[:len(l)-len(strings.TrimLeft(l, "\t"))]
	for j := i + 1; j < len(lines); j++ {
		if strings.HasPrefix(lines[j], ind+"}") {
			return j
		}
		if strings.TrimSpace(lines[j]) != "" && !strings.HasPrefix(lines[j], ind+"\t") && !strings.HasSuffix(strings.TrimSpace(lines[j]), ":") {
			return -1
		}
	}
	return -1
}

func main() {
	// A checker reject fails the build here, never falls back (codegen
	// fallback.go): a fallback would hide the compiler bug.
	if os.Getenv("MARMOT_PASSCHECK_STRICT") == "" {
		os.Setenv("MARMOT_PASSCHECK_STRICT", "1")
	}
	// Tier0 dev builds skip the MLIR verifier; the gates keep it on, so a
	// malformed module from the frontend fails here.
	if os.Getenv("MARMOT_VERIFY") == "" {
		os.Setenv("MARMOT_VERIFY", "1")
	}
	// Plain compiler output whoever runs the harness (marmot switches to
	// JSON under coding agents).
	os.Setenv("MARMOT_OUTPUT", "plain")
	flag.Parse()
	if *flIntp {
		*flExt2 = false // the interpreter's standard library has no fmt, json, sort or strings
	}
	modes, err := parseModes(*flMode)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fuzz:", err)
		os.Exit(2)
	}
	for _, m := range modes {
		if m.name == "dev-edit" {
			// A concurrent worker can already own the spool lock. In that
			// case even a synchronous runner returns without draining it.
			*flJ = 1
			if *flCov > 0 {
				fmt.Fprintln(os.Stderr, "fuzz: -coverage does not compare rebuilt programs. Use -modes dev.")
				os.Exit(2)
			}
		}
	}
	if *flGen != 0 {
		fmt.Print(program(*flGen))
		return
	}
	root, _ := os.Getwd()
	if os.Getenv("GOCACHE") == "" {
		os.Setenv("GOCACHE", filepath.Join(root, ".work", "gocache"))
	}
	work := filepath.Join(root, ".work", "fuzz")
	os.MkdirAll(work, 0o755)
	mroot := root
	if *flRoot != "" {
		mroot, err = filepath.Abs(*flRoot)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fuzz:", err)
			os.Exit(2)
		}
	}
	marmot := filepath.Join(mroot, "build", "bin", "marmot")
	if _, err := os.Stat(marmot); err != nil {
		fmt.Fprintln(os.Stderr, "fuzz: build/bin/marmot not found (make frontend)")
		os.Exit(2)
	}
	for _, m := range modes {
		if m.name != "race" {
			continue
		}
		// A missing race runtime fails every build in that mode; stop once here.
		if rt, _ := filepath.Glob(filepath.Join(mroot, "build", "lib", "race", "race_*.o")); len(rt) == 0 {
			fmt.Fprintln(os.Stderr, "fuzz: -modes race needs the race runtime in build/lib/race (make -C runtime/core race)")
			os.Exit(2)
		}
	}
	rn := &runner{root: root, mroot: mroot, work: work, marmot: marmot}
	if *flCov > 0 {
		rn.coverage(*flCov, *flSeed, modes)
		return
	}
	if *flN < 1 && *flFile == "" {
		fmt.Fprintln(os.Stderr, "fuzz: -n must be 1 or more")
		os.Exit(2)
	}
	var known []string
	if *flIntp {
		var err error
		if rn.interp, rn.std, err = buildInterp(root, work); err != nil {
			fmt.Fprintln(os.Stderr, "fuzz:", err)
			os.Exit(2)
		}
		known = interpKnown(filepath.Join(root, "tests", "fuzz", "interp_known.txt"))
	}
	ionly, iknown, iload, unavailable := 0, 0, 0, 0
	var wg sync.WaitGroup
	sem := make(chan struct{}, min(max(*flJ, 1), 4))
	var mu sync.Mutex
	fails := 0
	var fileSrc string
	if *flFile != "" {
		b, err := os.ReadFile(*flFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fuzz:", err)
			os.Exit(2)
		}
		fileSrc = string(b)
		*flN = 1
	}
	for i := 0; i < *flN; i++ {
		seed := *flSeed + int64(i)
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			src := fileSrc
			if *flFile == "" {
				src = program(seed)
			}
			if *flKeep {
				if _, err := saveSeed(filepath.Join(work, fmt.Sprintf("seed%d", seed)), ".go", src); err != nil {
					fmt.Fprintf(os.Stderr, "fuzz: cannot keep seed %d. %v\n", seed, err)
				}
			}
			first := rn.check(context.Background(), src, modes)
			ir := first.ir
			if ir.unavailable != "" || ir.load {
				mu.Lock()
				if ir.load {
					iload++
					fmt.Printf("FAIL seed %d: the interpreter did not load the program: %s\n", seed, ir.why)
				} else {
					unavailable++
					fmt.Printf("FAIL seed %d. The interpreter comparison is unavailable. %s\n", seed, ir.unavailable)
				}
				mu.Unlock()
				// Preserve a separate Marmot failure without assigning it a side.
				if !first.differs() {
					return
				}
			}
			if !first.differs() && ir.why != "" {
				// The interpreter alone differs: never a failure.
				k := knownLimit(known, ir)
				mu.Lock()
				defer mu.Unlock()
				if k != "" {
					iknown++
					return
				}
				ionly++
				base, err := saveSeed(filepath.Join(work, fmt.Sprintf("interp_seed%d", seed)), ".go", src, ".log")
				if err == nil {
					err = os.WriteFile(base+".log", []byte(ir.detail), 0o644)
				}
				if err != nil {
					fmt.Fprintf(os.Stderr, "fuzz: cannot save the interpreter difference for seed %d. %v\n", seed, err)
					return
				}
				fmt.Printf("interp only, seed %d: %s\n  program: %s\n  This is not a failure. Add the limit to tests/fuzz/interp_known.txt, or report an interpreter bug.\n", seed, ir.why, base+".go")
				return
			}
			if !first.differs() {
				return
			}
			base, err := saveSeed(filepath.Join(work, fmt.Sprintf("fail_seed%d", seed)), ".orig.go", src, ".go", ".log")
			if err != nil {
				mu.Lock()
				fails++
				fmt.Fprintf(os.Stderr, "FAIL seed %d: %s\nCannot save the original program. Skipping reduction. %v\n", seed, first.why, err)
				mu.Unlock()
				return
			}
			save := func(suffix string, data []byte) {
				if err := os.WriteFile(base+suffix, data, 0o644); err != nil {
					fmt.Fprintf(os.Stderr, "fuzz: cannot save the failure. %v\n", err)
				}
			}
			metadata := rn.metadata(first.failed)
			var replay comparison
			var note, cause string
			if *flShr {
				save(".log", failLog(seed, metadata, first, replay))
				src, replay, note = reduce(src, modes, first, rn.check)
				first.why += note
			}
			save(".go", []byte(src))
			if *flCause && (!*flShr || replay.reproduced) {
				cause = rn.cause(src, first.failed)
			}
			if cause != "" {
				metadata += cause + "\n"
				cause = "\n  " + cause
			}
			save(".log", failLog(seed, metadata, first, replay))
			mu.Lock()
			fails++
			fmt.Printf("FAIL seed %d: %s%s\n  program: %s.go (%d lines)\n  log: %s.log\n", seed, first.why, cause, base, strings.Count(src, "\n"), base)
			mu.Unlock()
		}()
	}
	wg.Wait()
	if *flIntp {
		fmt.Printf("interpreter: %d differences of the interpreter alone (%d known limits, %d new)\n", ionly+iknown, iknown, ionly)
		if unavailable > 0 {
			fmt.Printf("The interpreter timed out or failed to start for %d programs.\n", unavailable)
		}
	}
	fmt.Printf("%d programs, %d differences\n", *flN, fails)
	if fails > 0 || unavailable > 0 {
		os.Exit(1)
	}
	if rn.goFails > 0 {
		// Shrinking also builds programs that may not compile, so count only a clean run.
		if *flFile != "" {
			fmt.Printf("FAIL: stock Go could not build %s\n", *flFile)
		} else {
			fmt.Printf("FAIL: stock Go does not build %d of the programs: the generator writes wrong Go\n", rn.goFails)
		}
		os.Exit(1)
	}
	if rn.refFails > 0 {
		fmt.Printf("FAIL: the stock Go run of %d of the programs timed out or did not start, so they were not compared\n", rn.refFails)
		os.Exit(1)
	}
	if iload > 0 {
		fmt.Printf("FAIL: the interpreter did not load %d of the programs\n", iload)
		os.Exit(1)
	}
}

// coverage builds programs seed0..seed0+n-1 once per mode with the defaults and once with each
// default-on switch (internal/envtab) set to 0, and prints for each switch the number of programs
// it changes. A switch that changes no program is a blind spot: no generated program reaches the
// code it guards. The switch is the outer loop, so the standard library is built once per switch
// and mode. Each base build is done twice: a program whose two base builds differ is left out.
//
// A switch that changes the standard library or the runtime changes every executable. So each
// switch also builds a control program (the imports of the generated programs and an empty main).
// When the control changes, a program counts only if the names and sizes of its main.* functions
// or data symbols change.
func (rn *runner) coverage(n int, seed0 int64, ms []mode) {
	type build struct {
		exe, sig [32]byte // the executable; the names and sizes of the main.* functions
		ok       bool
	}
	type prog struct {
		dir  string
		base map[string]build // by mode name
	}
	newProg := func(name, src string) *prog {
		p := &prog{dir: filepath.Join(rn.work, name), base: map[string]build{}}
		os.MkdirAll(p.dir, 0o755)
		os.WriteFile(filepath.Join(p.dir, "p.go"), []byte(src), 0o644)
		return p
	}
	var progs []*prog
	for i := 0; i < n; i++ {
		progs = append(progs, newProg(fmt.Sprintf("cov%d", seed0+int64(i)), program(seed0+int64(i))))
	}
	ctl := newProg("covctl", controlProgram(program(seed0)))
	do := func(p *prog, m mode, tag string, extra ...string) build {
		exe := filepath.Join(p.dir, "cov-"+tag)
		args := append(append([]string{"build", "-o", exe}, m.args...), filepath.Join(p.dir, "p.go"))
		// MARMOT_KEEP_SYMBOLS keeps the symbol table for mainSig.
		env := append(append([]string{"MARMOT_ROOT=" + rn.mroot, "MARMOT_CACHE_MAX_MB=" + covCacheMB, "MARMOT_KEEP_SYMBOLS=1"}, tier1Off()...), extra...)
		b, bad := sh(5*time.Minute, rn.root, env, rn.marmot, args...)
		defer os.Remove(exe)
		if bad != "" || b.code != 0 {
			return build{}
		}
		data, err := os.ReadFile(exe)
		if err != nil {
			return build{}
		}
		return build{exe: sha256.Sum256(data), sig: mainSig(exe), ok: true}
	}
	each := func(f func(p *prog)) {
		var wg sync.WaitGroup
		sem := make(chan bool, max(*flJ, 1))
		for _, p := range progs {
			wg.Add(1)
			sem <- true
			go func() {
				defer wg.Done()
				f(p)
				<-sem
			}()
		}
		wg.Wait()
	}
	switches := defaultOnSwitches()
	if *flCovSw != "" {
		var only []string
		for s := range strings.SplitSeq(*flCovSw, ",") {
			if !slices.Contains(switches, s) {
				fmt.Fprintf(os.Stderr, "fuzz: -coverage-switches: %s is not a default-on switch in internal/envtab\n", s)
				os.Exit(2)
			}
			if !slices.Contains(only, s) {
				only = append(only, s)
			}
		}
		switches = only
	}
	nobuild := 0                           // switch builds that fail
	hits := map[string]map[string]int{}    // mode, switch: programs that change
	viaStd := map[string]map[string]bool{} // mode, switch: the control program changes
	used := map[string]int{}               // mode: programs with a stable base
	var mu sync.Mutex
	for _, m := range ms {
		mn := cmp.Or(m.name, "dev")
		hits[mn], viaStd[mn] = map[string]int{}, map[string]bool{}
		c1, c2 := do(ctl, m, mn+"-a"), do(ctl, m, mn+"-b")
		if !c1.ok || c1.exe != c2.exe {
			// Without the control, no count can be trusted: stop.
			fmt.Fprintf(os.Stderr, "fuzz: -coverage: %s: the control program does not build, or not the same twice\n", mn)
			os.Exit(2)
		}
		each(func(p *prog) {
			b1, b2 := do(p, m, mn+"-a"), do(p, m, mn+"-b")
			if b1.ok && b1.sig == [32]byte{} {
				// Without main.* symbols every count with * would be 0.
				fmt.Fprintf(os.Stderr, "fuzz: -coverage: %s: the %s executable has no main.* function symbols\n", filepath.Join(p.dir, "p.go"), mn)
				os.Exit(2)
			}
			if b1.ok && b2.ok && b1.exe == b2.exe {
				mu.Lock()
				p.base[mn] = b1
				used[mn]++
				mu.Unlock()
			}
		})
		if used[mn]*2 < len(progs) {
			// A generator that writes programs that do not build makes every switch look blind.
			fmt.Fprintf(os.Stderr, "fuzz: -coverage: %s: only %d of %d programs build the same twice\n", mn, used[mn], len(progs))
			os.Exit(2)
		}
		for _, s := range switches {
			cs := do(ctl, m, mn+"-s", s+"=0")
			if !cs.ok {
				// An empty hash would read as "the control changes".
				fmt.Fprintf(os.Stderr, "fuzz: -coverage: %s %s=0: the control program does not build\n", mn, s)
				os.Exit(2)
			}
			std := cs.exe != c1.exe
			viaStd[mn][s] = std
			each(func(p *prog) {
				mu.Lock()
				base, ok := p.base[mn]
				mu.Unlock()
				if !ok {
					return
				}
				b := do(p, m, mn+"-s", s+"=0")
				if !b.ok {
					// A build that fails is not "no change".
					mu.Lock()
					nobuild++
					mu.Unlock()
					fmt.Fprintf(os.Stderr, "fuzz: -coverage: %s %s=0: %s does not build\n", mn, s, filepath.Join(p.dir, "p.go"))
					return
				}
				if !std && b.exe != base.exe || std && b.sig != base.sig {
					mu.Lock()
					hits[mn][s]++
					mu.Unlock()
				}
			})
			fmt.Fprintf(os.Stderr, "coverage: %s %s: %d of %d programs change (control changes: %v)\n", mn, s, hits[mn][s], used[mn], std)
		}
	}
	fmt.Print(coverageTable(switches, ms, hits, viaStd, used))
	allow, err := coverageAllow(filepath.Join(rn.root, "tests", "fuzz", "coverage_allow.txt"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "fuzz:", err)
		os.Exit(2)
	}
	bad, failed := coverageCheck(switches, hits, allow)
	if nobuild > 0 {
		fmt.Printf("FAIL coverage: %d builds with a switch at 0 fail\n", nobuild)
		failed = true
	}
	for _, b := range bad {
		if *flIntp {
			// The -interp generators leave out the -ext2 shapes, so they reach fewer
			// switches: only the run with the default generators fails.
			b = strings.Replace(b, "FAIL coverage:", "note coverage (-interp):", 1)
		}
		fmt.Println(b)
	}
	if failed && (!*flIntp || nobuild > 0) {
		os.Exit(1)
	}
}

// coverageAllow reads tests/fuzz/coverage_allow.txt: a switch and a reason per line.
func coverageAllow(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	on := defaultOnSwitches()
	allow := map[string]string{}
	for i, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		name, reason, _ := strings.Cut(l, " ")
		switch {
		case strings.TrimSpace(reason) == "":
			return nil, fmt.Errorf("%s:%d: %s has no reason", path, i+1, name)
		case !slices.Contains(on, name):
			return nil, fmt.Errorf("%s:%d: %s is not a default-on switch in internal/envtab", path, i+1, name)
		case allow[name] != "":
			return nil, fmt.Errorf("%s:%d: %s is listed twice", path, i+1, name)
		}
		allow[name] = reason
	}
	return allow, nil
}

// coverageCheck returns a FAIL line for each switch that changes no program and is not in the
// allow file, and a note for each listed switch that changes a program. failed reports a FAIL line.
func coverageCheck(switches []string, hits map[string]map[string]int, allow map[string]string) (out []string, failed bool) {
	for _, s := range switches {
		n := 0
		for _, h := range hits {
			n += h[s]
		}
		switch _, ok := allow[s]; {
		case n == 0 && !ok:
			out = append(out, "FAIL coverage: "+s+" changes no program, and coverage_allow.txt does not list it")
			failed = true
		case n > 0 && ok:
			out = append(out, fmt.Sprintf("note coverage: %s changes %d programs: remove its line from coverage_allow.txt", s, n))
		}
	}
	return out, failed
}

// covCacheMB is the cache size for -coverage: it keeps the standard library of every switch.
const covCacheMB = "8192"

// controlProgram keeps the package clause, the imports and the top-level var lines of a generated
// program, up to its first func or type declaration, and adds an empty main.
func controlProgram(src string) string {
	var b strings.Builder
	for _, l := range strings.SplitAfter(src, "\n") {
		if strings.HasPrefix(l, "func ") || strings.HasPrefix(l, "type ") {
			break
		}
		b.WriteString(l)
	}
	b.WriteString("\nfunc main() {}\n")
	return b.String()
}

// mainSig hashes the sorted names and sizes of the main.* functions and data symbols of an
// executable. The sizes do not depend on where the linker puts them, so only a change in the
// code or the static data of the generated program changes the hash. An executable without
// main.* functions hashes to the zero value.
func mainSig(exe string) [32]byte {
	f, err := elf.Open(exe)
	if err != nil {
		return [32]byte{}
	}
	defer f.Close()
	syms, err := f.Symbols()
	if err != nil {
		return [32]byte{}
	}
	var lines []string
	funcs := 0
	for _, s := range syms {
		if !strings.HasPrefix(s.Name, "main.") {
			continue
		}
		switch elf.ST_TYPE(s.Info) {
		case elf.STT_FUNC:
			lines = append(lines, fmt.Sprintf("F %s %d", s.Name, s.Size))
			funcs++
		case elf.STT_OBJECT:
			lines = append(lines, fmt.Sprintf("D %s %d", s.Name, s.Size))
		}
	}
	if funcs == 0 {
		return [32]byte{}
	}
	slices.Sort(lines)
	return sha256.Sum256([]byte(strings.Join(lines, "\n")))
}

// coverageTable formats the result of coverage: one row per switch with the programs that change
// in each mode, then the blind spots (no program changes in any mode). A count with * is one
// where the control program changes too.
func coverageTable(switches []string, ms []mode, hits map[string]map[string]int, viaStd map[string]map[string]bool, used map[string]int) string {
	var s strings.Builder
	var names []string
	for _, m := range ms {
		names = append(names, cmp.Or(m.name, "dev"))
	}
	fmt.Fprintf(&s, "%-28s", "switch")
	for _, n := range names {
		fmt.Fprintf(&s, " %10s", n)
	}
	s.WriteString("\n")
	var blind []string
	for _, sw := range switches {
		fmt.Fprintf(&s, "%-28s", sw)
		total := 0
		for _, n := range names {
			mark := " "
			if viaStd[n][sw] {
				mark = "*"
			}
			fmt.Fprintf(&s, " %10s", fmt.Sprintf("%d/%d%s", hits[n][sw], used[n], mark))
			total += hits[n][sw]
		}
		s.WriteString("\n")
		if total == 0 {
			blind = append(blind, sw)
		}
	}
	s.WriteString("* the control program changes too: the count compares the names and sizes of main.* functions and data\n")
	fmt.Fprintf(&s, "blind spots: %d of %d switches change no program\n", len(blind), len(switches))
	for _, b := range blind {
		fmt.Fprintf(&s, "  %s\n", b)
	}
	return s.String()
}

// defaultOnSwitches returns the switches and Config entries that are on by default
// (internal/envtab), each of which =0 turns off. New entries join on their own. A default-on
// Config entry such as MARMOT_KEEP_RECURSION changes code as a switch does, so -coverage and
// -cause try it too.
func defaultOnSwitches() []string {
	var out []string
	for _, v := range envtab.Table {
		if (v.Kind == envtab.Switch || v.Kind == envtab.Config) && v.Default == "on" {
			out = append(out, v.Name)
		}
	}
	return out
}

// cause rebuilds src in mode m once with each default-on switch set to 0 and names the
// switches that make the difference go away. For a -release difference it also tries -O 2.
// "" when stock Go rejects the program or src no longer differs.
func (rn *runner) cause(src string, m mode) string {
	rn.mu.Lock()
	rn.n++
	id := rn.n
	rn.mu.Unlock()
	dir := filepath.Join(rn.work, fmt.Sprint("c", id))
	os.MkdirAll(dir, 0o755)
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "p.go")
	os.WriteFile(file, []byte(src), 0o644)
	if ref, bad := sh(2*time.Minute, rn.root, nil, "go", "build", "-o", filepath.Join(dir, "ref"), file); bad != "" || ref.code != 0 {
		return ""
	}
	want, bad := sh(10*time.Second, dir, nil, filepath.Join(dir, "ref"))
	if bad != "" {
		return ""
	}
	differs := func(extra ...string) bool {
		if m.name == "dev-edit" {
			return rn.checkVersions(context.Background(), dir, src, []mode{m}, extra...).differs()
		}
		return rn.checkMode(context.Background(), dir, file, src, m, want, extra...).differs()
	}
	if !differs() {
		return ""
	}
	var off []string
	for _, s := range defaultOnSwitches() {
		if !differs(s + "=0") {
			off = append(off, s)
		}
	}
	c := "No single switch made the program pass."
	if len(off) > 0 {
		c = "cause: " + strings.Join(off, ", ") + " (passes with =0)."
	}
	if slices.Contains(m.args, "-release") {
		if !rn.checkMode(context.Background(), dir, file, src, mode{"O2", []string{"-O", "2"}}, want).differs() {
			c += " The program passes at -O 2."
		} else {
			c += " The program also fails at -O 2."
		}
	}
	return c
}

// buildInterp builds tests/fuzz/interp into work and finds the interpreter's standard
// library in the module cache copy of golang.org/x/tools.
func buildInterp(root, work string) (bin, std string, err error) {
	bin = filepath.Join(work, "interp")
	if o, bad := sh(5*time.Minute, root, nil, "go", "build", "-o", bin, "./tests/fuzz/interp"); bad != "" || o.code != 0 {
		return "", "", fmt.Errorf("go build ./tests/fuzz/interp: %s%s%s", bad, o.stdout, o.stderr)
	}
	o, bad := sh(time.Minute, root, nil, "go", "list", "-m", "-f", "{{.Dir}}", "golang.org/x/tools")
	if bad != "" || o.code != 0 {
		return "", "", fmt.Errorf("go list -m golang.org/x/tools: %s%s%s", bad, o.stdout, o.stderr)
	}
	std = filepath.Join(strings.TrimSpace(o.stdout), "go", "ssa", "interp", "testdata", "src")
	if _, err := os.Stat(filepath.Join(std, "runtime")); err != nil {
		return "", "", fmt.Errorf("the interpreter's standard library is not in %s", std)
	}
	return bin, std, nil
}

// interpKnown reads the known limits of the interpreter: one text per line, matched
// against the interpreter's difference and its stderr. # starts a comment.
func interpKnown(path string) []string {
	b, _ := os.ReadFile(path)
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if i := strings.Index(l, "#"); i >= 0 {
			l = l[:i]
		}
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// knownLimit returns the known limit that explains the interpreter's difference, or "".
func knownLimit(known []string, ir interpResult) string {
	for _, k := range known {
		if strings.Contains(ir.why, k) || strings.Contains(ir.errs, k) {
			return k
		}
	}
	return ""
}

// killGroupOnCancel runs cmd in its own process group and kills the whole group when the
// context ends, so children of a hung compile or test never outlive it.
func killGroupOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

func stressEnv() []string {
	if *flStr {
		return []string{"MARMOT_GCSTRESS=1"}
	}
	return nil
}

// tier1Off keeps background tier 1 out of the runs (it would compete for
// cores with the builds being measured) unless MARMOT_TIER1 is set.
func tier1Off() []string {
	if os.Getenv("MARMOT_TIER1") != "" {
		return nil
	}
	return []string{"MARMOT_TIER1=0"}
}
