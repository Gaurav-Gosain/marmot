// Command check re-checks go-bce on real compiler output, independently of LLVM and of the
// backend: every check the pass removed must be justified by a go-bce rule as
// proved in verify/bend.
//
//	check -before in.mlir -after out.mlir [-report bce.report]
//	check -loops-report loops.json
//	check -gcdata prog.mlir PACKAGES [-goos GOOS -goarch GOARCH]
//	check -gcsites prog.mlir (go dialect)
//	check -opendefers prog.mlir (llvm dialect)
//	check -loops-version-report version.jsonl
//	check -tier0decide report (MARMOT_TIER0_DECIDE_REPORT=FILE of dev builds; tier0decide.go)
//
// in.mlir is the go dialect MLIR the frontend emits (marmot build -dialect=go -emit mlir),
// out.mlir is `marmot-opt --go-bce in.mlir`. go.index checks are matched one to one (the
// pass only sets nocheck); go.bounds_check and go.nil_check ops the pass erased are found
// per block by matching the remaining ones on a renaming-free description of their
// operands. Exit status 1 when a removal has no justification, 2 on a usage or read error.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
)

func main() {
	// Plain compiler output whoever runs the harness (marmot switches to
	// JSON under coding agents).
	os.Setenv("MARMOT_OUTPUT", "plain")
	before := flag.String("before", "", "go dialect MLIR before go-bce")
	after := flag.String("after", "", "the same after go-bce")
	verbose := flag.Bool("v", false, "print every justified removal")
	report := flag.String("report", "", "the certificate from --go-bce='report=FILE': validate the rule the pass names for each removal")
	loopsReport := flag.String("loops-report", "", "a Rule P report (-loops-report=FILE): check it alone")
	gcsites := flag.String("gcsites", "", "MLIR whose allocation sites (go dialect) and stores into allocated objects (either dialect) to check against their descriptors")
	gcdata := flag.String("gcdata", "", "MLIR whose type descriptor bitmaps to check; the arguments are the packages it was built from")
	gcbin := flag.String("gcbin", "", "a marmot -work directory: check the type descriptors of the linked program (nopcln.exe) against its MLIR")
	goos := flag.String("goos", runtime.GOOS, "-gcdata, -gcsites: the GOOS the MLIR was built for")
	goarch := flag.String("goarch", runtime.GOARCH, "-gcdata, -gcsites: the GOARCH the MLIR was built for (wasm: 4-byte pointers, one bitmap bit per 4 bytes)")
	escape := flag.Bool("escape", false, "-before and -after are the MLIR before and after go-escape: check its stack decisions and go.noescape summaries")
	versionReport := flag.String("loops-version-report", "", "a Rule V report (-loops-version-report=FILE): check every versioned loop against RuleV.lean")
	opendefers := flag.String("opendefers", "", "llvm dialect MLIR whose open-coded defer runners and exit sequences to check")
	tier0 := flag.String("tier0decide", "", "a tier0 branch decision report (MARMOT_TIER0_DECIDE_REPORT=FILE): justify every decided branch")
	cards := flag.Bool("cards", false, "the arguments are the llvm dialect MLIR modules of one program built with MARMOT_WB=cards: check that every pointer store and copy into memory that may be the heap has a card mark")
	flag.Parse()
	if *cards {
		m, err := modelFor(*goarch)
		if err != nil {
			fmt.Fprintln(os.Stderr, "check:", err)
			os.Exit(2)
		}
		tgt = m
		os.Exit(runCards(flag.Args()))
	}
	if *tier0 != "" {
		funcs, decisions, bad, err := CheckTier0Decide(*tier0)
		if err != nil {
			fmt.Fprintln(os.Stderr, "check:", err)
			os.Exit(2)
		}
		for _, b := range bad {
			fmt.Println("MISMATCH", b)
		}
		fmt.Printf("check: %d functions, %d decided branches, %d mismatches\n", funcs, decisions, len(bad))
		if len(bad) > 0 {
			os.Exit(1)
		}
		return
	}
	if *versionReport != "" {
		loops, checks, trusted, bad, err := CheckVersionReportT(*versionReport)
		if err != nil {
			fmt.Fprintln(os.Stderr, "check:", err)
			os.Exit(2)
		}
		for _, b := range bad {
			fmt.Println("MISMATCH", b)
		}
		fmt.Printf("check: %d versioned loops, %d dropped checks, %d guards proved by ScalarEvolution (trusted), %d mismatches\n", loops, checks, trusted, len(bad))
		if len(bad) > 0 {
			os.Exit(1)
		}
		return
	}
	if *opendefers != "" {
		r, err := CheckOpenDefers(*opendefers)
		if err != nil {
			fmt.Fprintln(os.Stderr, "check:", err)
			os.Exit(2)
		}
		for _, b := range r.bad {
			fmt.Println("MISMATCH", b)
		}
		fmt.Printf("check: %d functions with open-coded defers, %d runners, %d defers, %d mismatches\n", r.parents, r.runners, r.defers, len(r.bad))
		if len(r.bad) > 0 {
			os.Exit(1)
		}
		return
	}
	if *gcdata != "" || *gcsites != "" || *gcbin != "" {
		m, err := modelFor(*goarch)
		if err != nil {
			fmt.Fprintln(os.Stderr, "check:", err)
			os.Exit(2)
		}
		tgt, tgtGOOS = m, *goos
	}
	if *gcbin != "" && tgt.ps != 8 {
		fmt.Fprintln(os.Stderr, "check: -gcbin reads 64-bit Mach-O only")
		os.Exit(2)
	}
	if *gcbin != "" {
		r, err := checkGCBin(*gcbin)
		if err != nil {
			fmt.Fprintln(os.Stderr, "check:", err)
			os.Exit(2)
		}
		for _, b := range r.bad {
			fmt.Println("MISMATCH", b)
		}
		fmt.Printf("check: %d linked type descriptors checked, %d mismatches, %d not linked\n", r.checked, len(r.bad), r.missing)
		if len(r.bad) > 0 {
			os.Exit(1)
		}
		return
	}
	if *gcsites != "" {
		r, err := checkSites(*gcsites)
		if err != nil {
			fmt.Fprintln(os.Stderr, "check:", err)
			os.Exit(2)
		}
		st, err := checkStores(*gcsites)
		if err != nil {
			fmt.Fprintln(os.Stderr, "check:", err)
			os.Exit(2)
		}
		r.bad = append(r.bad, st.bad...)
		for _, b := range r.bad {
			fmt.Println("MISMATCH", b)
		}
		if *verbose {
			for _, s := range r.skips {
				fmt.Println("skipped", s)
			}
		}
		fmt.Printf("check: %d allocation sites checked, %d stores into allocated objects checked (%d unparsed), %d mismatches, %d skipped\n", r.checked, st.checked, st.skipped, len(r.bad), r.skipped)
		if len(r.bad) > 0 {
			os.Exit(1)
		}
		return
	}
	if *gcdata != "" {
		r, err := checkGCData(*gcdata, flag.Args())
		if err != nil {
			fmt.Fprintln(os.Stderr, "check:", err)
			os.Exit(2)
		}
		for _, b := range r.bad {
			fmt.Println("MISMATCH", b)
		}
		if *verbose {
			for _, s := range r.skips {
				fmt.Println("skipped", s)
			}
		}
		fmt.Printf("check: %d type descriptors checked, %d mismatches, %d skipped\n", r.checked, len(r.bad), r.skipped)
		if len(r.bad) > 0 {
			os.Exit(1)
		}
		return
	}
	if *loopsReport != "" {
		n, bad, unv, err := CheckLoopsReport(*loopsReport)
		if err != nil {
			fmt.Fprintln(os.Stderr, "check:", err)
			os.Exit(2)
		}
		for _, b := range bad {
			fmt.Println(b)
		}
		for _, u := range unv {
			fmt.Println("unverified:", u)
		}
		fmt.Printf("check: %d parallel loops, %d problems, %d claims not re-checkable (symbolic)\n", n, len(bad), len(unv))
		if len(bad) > 0 {
			os.Exit(1)
		}
		return
	}
	if *before == "" || *after == "" {
		flag.Usage()
		os.Exit(2)
	}
	if *escape {
		r, err := CheckEscape(*before, *after)
		if err != nil {
			fmt.Fprintln(os.Stderr, "check:", err)
			os.Exit(2)
		}
		for _, b := range r.Bad {
			fmt.Println("REJECT", b)
		}
		fmt.Printf("check: %d stack allocations, %d go.noescape summaries checked, %d declaration contracts trusted, %d rejected\n", r.Stack, r.Summaries, r.Trusted, len(r.Bad))
		if len(r.Bad) > 0 {
			os.Exit(1)
		}
		return
	}
	rs, err := CheckFiles(*before, *after)
	if err == nil && *report != "" {
		rs, err = CheckReport(*before, *after, *report)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "check:", err)
		os.Exit(2)
	}
	bad := 0
	for _, r := range rs {
		if r.Rule == "" {
			bad++
			fmt.Println(r)
		} else if *verbose {
			fmt.Println(r)
		}
	}
	fmt.Printf("check: %d removals, %d without justification\n", len(rs), bad)
	if bad > 0 {
		os.Exit(1)
	}
}

func readFuncs(path string) (map[string]*Func, []string, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer fh.Close()
	fns, err := Parse(fh)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %v", path, err)
	}
	m := map[string]*Func{}
	var order []string
	for _, f := range fns {
		m[f.Name] = f
		order = append(order, f.Name)
	}
	return m, order, nil
}

// CheckFiles marks the removed checks of every function and justifies each.
func CheckFiles(beforePath, afterPath string) ([]Result, error) {
	bf, order, err := readFuncs(beforePath)
	if err != nil {
		return nil, err
	}
	af, _, err := readFuncs(afterPath)
	if err != nil {
		return nil, err
	}
	var out []Result
	for _, name := range order {
		f, g := bf[name], af[name]
		if g == nil {
			return nil, fmt.Errorf("function %s missing after go-bce", name)
		}
		if len(f.Blocks) != len(g.Blocks) {
			return nil, fmt.Errorf("%s: block count changed (%d -> %d)", name, len(f.Blocks), len(g.Blocks))
		}
		cs, ds := checksOf(f), checksOf(g)
		d := newDom(f)
		applyN3(f, d, cs)
		if err := markRemoved(f, g, cs, ds); err != nil {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		var kept []*Check
		for _, c := range cs {
			if !c.Removed {
				kept = append(kept, c)
			}
		}
		for _, c := range cs {
			if !c.Removed {
				continue
			}
			rule, why := Justify(f, d, c, kept)
			out = append(out, Result{Func: name, Rule: rule, Why: why, Check: c})
		}
	}
	return out, nil
}

// CheckReport validates the pass's own claims, and that they name exactly the checks that
// disappeared between before and after.
func CheckReport(beforePath, afterPath, reportPath string) ([]Result, error) {
	bf, order, err := readFuncs(beforePath)
	if err != nil {
		return nil, err
	}
	af, _, err := readFuncs(afterPath)
	if err != nil {
		return nil, err
	}
	rep, err := readReport(reportPath)
	if err != nil {
		return nil, err
	}
	var out []Result
	for _, name := range order {
		f, g := bf[name], af[name]
		if g == nil {
			return nil, fmt.Errorf("function %s missing after go-bce", name)
		}
		cs, ds := checksOf(f), checksOf(g)
		d := newDom(f)
		applyN3(f, d, cs)
		if err := markRemoved(f, g, cs, ds); err != nil {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		claimed := map[int]bool{}
		moved := map[int]bool{}
		for _, cl := range rep[name] {
			if cl.Rule == "N3" {
				moved[cl.Idx] = true
			} else {
				claimed[cl.Idx] = true
			}
			var c *Check
			if cl.Idx >= 0 && cl.Idx < len(cs) {
				c = cs[cl.Idx]
			} else {
				c = &Check{Kind: "?", Op: &Op{Block: f.Blocks[0]}}
			}
			why := checkClaim(f, d, cs, cl)
			r := Result{Func: name, Check: c, Rule: cl.Rule}
			if why != "" {
				r.Rule, r.Why = "", "claimed "+cl.Rule+": "+why
			} else if !c.Removed && cl.Rule != "N3" {
				r.Rule, r.Why = "", "claimed removed but still present"
			}
			out = append(out, r)
		}
		for i, c := range cs {
			if c.Removed && !claimed[i] {
				out = append(out, Result{Func: name, Check: c, Why: "removed without a claim in the report"})
			}
			if c.Moved && !moved[i] {
				out = append(out, Result{Func: name, Check: c, Why: "moved to its base without an N3 claim in the report"})
			}
		}
	}
	return out, nil
}

func markRemoved(f, g *Func, cs, ds []*Check) error {
	// go.index: one to one, in walk order
	var ci, di []*Check
	for _, c := range cs {
		if c.Kind == "index" {
			if c.Removed {
				return fmt.Errorf("input already has nocheck indexing")
			}
			ci = append(ci, c)
		}
	}
	for _, c := range ds {
		if c.Kind == "index" {
			di = append(di, c)
		}
	}
	if len(ci) != len(di) {
		return fmt.Errorf("go.index count changed (%d -> %d)", len(ci), len(di))
	}
	for k := range ci {
		ci[k].Removed = di[k].Removed
	}
	// go.bounds_check, go.nil_check: per block, the remaining ones are a subsequence
	for bi := range f.Blocks {
		var bs, as []*Check
		for _, c := range cs {
			if c.Kind != "index" && c.Op.Block == f.Blocks[bi] {
				bs = append(bs, c)
			}
		}
		for _, c := range ds {
			if c.Kind != "index" && c.Op.Block == g.Blocks[bi] {
				as = append(as, c)
			}
		}
		j := 0
		for _, a := range as {
			sa := sig(g, a)
			for j < len(bs) && sig(f, bs[j]) != sa {
				bs[j].Removed = true
				j++
			}
			if j == len(bs) {
				return fmt.Errorf("block %s: cannot match the remaining %s check %s", f.Blocks[bi].Name, a.Kind, sa)
			}
			j++
		}
		for ; j < len(bs); j++ {
			bs[j].Removed = true
		}
	}
	return nil
}

func sig(f *Func, c *Check) string {
	if c.Kind == "nil" {
		return "nil(" + desc(f, c.P, 3) + ")"
	}
	return c.Kind + "(" + desc(f, c.I, 3) + "," + desc(f, c.N, 3) + ")"
}

// desc describes a value without its SSA name, so that the two printings agree.
func desc(f *Func, v string, depth int) string {
	if b := f.ArgOf[v]; b != nil {
		return fmt.Sprintf("arg%d.%d", b.Index, f.ArgIdx[v])
	}
	if c, t, ok := f.Const(v); ok {
		return fmt.Sprintf("%d:%s", c, t)
	}
	op := f.Def[v]
	if op == nil {
		if i, ok := f.FArg[v]; ok {
			return fmt.Sprintf("farg%d", i)
		}
		return "?"
	}
	if depth == 0 {
		return op.Name
	}
	var parts []string
	for _, o := range op.Operands {
		parts = append(parts, desc(f, o, depth-1))
	}
	extra := ""
	if op.Name == "llvm.extractvalue" {
		if m := reEVPos.FindStringSubmatch(op.Text); m != nil {
			extra = "[" + m[1] + "]"
		}
	}
	// Ordinal among the ops of the same name in the block, so that two calls of one
	// function are told apart. go-bce inserts llvm.icmp (for llvm.intr.assume) and erases
	// only checks, so other ordinals are the same in both printings.
	if op.Name != "llvm.icmp" {
		k := 0
		for _, o := range op.Block.Ops[:op.Pos] {
			if o.Name == op.Name {
				k++
			}
		}
		extra += fmt.Sprintf("#%d", k)
	}
	return fmt.Sprintf("%s@%d%s(%s)", op.Name, op.Block.Index, extra, strings.Join(parts, ","))
}
