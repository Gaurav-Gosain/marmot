package diag

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The linkers' texts for a failed link: ld64 (darwin), GNU ld and gold,
// and lld (ELF, wasm-ld). The CodeLink class (codes.go) and linkDiags read
// the same table, so a linker's failure is never an internal error.
const linkText = `Undefined symbols for architecture|undefined reference to|undefined symbol: |duplicate symbol|multiple definition of|linker command failed`

var (
	reLinkFail = lazy(linkText)
	// The tool that ran the link: marmot links through clang, and wasm
	// builds through wasm-ld ("NAME failed: exit status 1").
	reLinkTool = lazy(`^(clang|clang\+\+|ld|ld\.lld|ld64\.lld|wasm-ld)( failed: |: error: linker command failed)`)
	// One undefined symbol per match: ld64, GNU ld, lld.
	reUndefSym = lazy(`"_?([^"]+)", referenced from|undefined reference to [` + "`" + `']_?([^'` + "`" + `]+)'|undefined symbol: _?(\S+)`)
	// One duplicate symbol per match: lld, ld64, GNU ld.
	reDupSym = lazy(`duplicate symbol: _?(\S+)|duplicate symbol '_?([^']+)'|multiple definition of [` + "`" + `']_?([^'` + "`" + `]+)'`)
	// The source position of a reference. lld: ">>> referenced by f.go:14
	// (/abs/f.go:14)"; GNU ld: "/abs/f.go:14: undefined reference to ...".
	reLldRef = lazy(`>>> referenced by [^\s(]+:\d+ \(([^()]+\.(?:go|mgo|s|c)):(\d+)\)`)
	reGnuRef = lazy(`^((?:[A-Za-z]:)?[^:\s][^:]*\.(?:go|mgo|s|c)):(\d+):(?:\(\S+\):)? (?:undefined reference|multiple definition)`)
)

// linkDiags replaces the diagnostics of a failed link (the header of the
// tool that ran the linker and the linker's own lines) with one CodeLink
// diagnostic. Other diagnostics stay. text is the whole error text.
func (r *Reporter) linkDiags(ds []Diagnostic, text string) []Diagnostic {
	var out []Diagnostic
	at := -1
	for _, d := range ds {
		if d.Code == CodeLink || reLinkTool.MatchString(d.Message) || reLinkFail.MatchString(d.Message) {
			if at < 0 {
				at = len(out)
				out = append(out, Diagnostic{Kind: "diagnostic", Severity: Error, Code: CodeLink})
			}
			continue
		}
		out = append(out, d)
	}
	if at < 0 {
		return ds
	}
	r.linkError(&out[at], text)
	return out
}

// linkError names the missing (or duplicate) symbols and the source lines
// that reference them. A missing C function that marmot calls itself
// (marmotC) is a marmot bug and gets a report bundle; another C function
// needs a library that the program's cgo directives do not link.
func (r *Reporter) linkError(d *Diagnostic, full string) {
	type ref struct {
		sym  string
		file string
		line int
	}
	undef, dup := map[string]bool{}, map[string]bool{}
	var refs []ref
	seenRef := map[ref]bool{}
	cur := ""
	for _, l := range strings.Split(full, "\n") {
		if m := reUndefSym.FindStringSubmatch(l); m != nil {
			cur = m[1] + m[2] + m[3]
			undef[cur] = true
		} else if m := reDupSym.FindStringSubmatch(l); m != nil {
			cur = m[1] + m[2] + m[3]
			dup[cur] = true
		}
		var file string
		var line int
		if m := reLldRef.FindStringSubmatch(l); m != nil {
			file, line = m[1], atoi(m[2])
		} else if m := reGnuRef.FindStringSubmatch(l); m != nil {
			file, line = m[1], atoi(m[2])
		}
		if file != "" && line > 0 && cur != "" {
			k := ref{cur, file, line}
			if !seenRef[k] {
				seenRef[k] = true
				refs = append(refs, k)
			}
		}
	}
	list := func(set map[string]bool) []string {
		s := make([]string, 0, len(set))
		for k := range set {
			s = append(s, k)
		}
		sort.Strings(s)
		return s
	}
	names := func(s []string) string {
		show := s
		if len(show) > 8 {
			show = show[:8]
		}
		t := strings.Join(show, ", ")
		if len(s) > len(show) {
			t += ", ..."
		}
		return t
	}
	// count: "undefined symbol: floorf", "2 undefined symbols: ceilf, floorf".
	count := func(what string, s []string) string {
		if len(s) == 1 {
			return what + " symbol: " + s[0]
		}
		return fmt.Sprintf("%d %s symbols: %s", len(s), what, names(s))
	}
	us, ds := list(undef), list(dup)
	switch {
	case len(us) > 0:
		d.Message = "link failed: " + count("undefined", us)
	case len(ds) > 0:
		d.Message = "link failed: " + count("duplicate", ds)
	default:
		d.Message = "link failed"
	}
	if len(ds) > 0 && len(us) > 0 {
		d.Notes = append(d.Notes, count("duplicate", ds))
	}
	for i, x := range refs {
		if i == 8 {
			break
		}
		sp := Span{File: x.file, Line: x.line}
		msg := "references " + x.sym
		if dup[x.sym] {
			msg = "defines " + x.sym
		}
		if i == 0 {
			d.Span, d.Primary = sp, msg
			continue
		}
		d.Related = append(d.Related, Related{Span: sp, Message: msg})
	}
	var ours, other []string // C functions: marmot's own, and the program's
	gosyms := 0
	for _, s := range us {
		switch {
		case strings.Contains(s, "."):
			gosyms++
		case marmotC(s):
			ours = append(ours, s)
		default:
			other = append(other, s)
		}
	}
	if len(ours) > 0 {
		d.Help = append(d.Help, fmt.Sprintf("marmot calls C functions that it does not link (%s). This is a marmot bug. Report it with the bundle.", names(ours)))
		if bundle, err := r.writeBundle(full); err == nil {
			d.Bundle = bundle
		}
	}
	if len(other) > 0 {
		d.Help = append(d.Help, fmt.Sprintf("no linked C library defines %s. Add the library with #cgo LDFLAGS: -lNAME or #cgo pkg-config: NAME.", names(other)))
	}
	if gosyms > 0 {
		d.Help = append(d.Help, "a function without a body (assembly or a runtime hook) has no marmot implementation; if it is in the standard library, please report it")
	}
	if len(ds) > 0 {
		d.Help = append(d.Help, "two object files define the same symbol. If one of them is the marmot runtime, this is a marmot bug. Report it.")
	}
}

// marmotC is true for the C functions that marmot itself calls: the math
// and C library functions LLVM lowers float operations and memory
// intrinsics to, the 128-bit integer helpers, and the runtime (rt_). No
// build links the math library, so a missing one is a marmot bug. Any other
// C function comes from a library the program's cgo code needs.
func marmotC(s string) bool {
	if strings.HasPrefix(s, "rt_") {
		return true
	}
	if marmotCNames[s] {
		return true
	}
	t, ok := strings.CutSuffix(s, "f") // the float32 form: floorf, fmaf
	return ok && marmotMath[t]
}

var marmotMath = map[string]bool{
	"floor": true, "ceil": true, "trunc": true, "round": true, "roundeven": true, "rint": true, "nearbyint": true,
	"lround": true, "llround": true, "lrint": true, "llrint": true, "fma": true, "fmin": true, "fmax": true,
	"sqrt": true, "fmod": true, "frexp": true, "ldexp": true, "copysign": true, "fabs": true,
	"sin": true, "cos": true, "tan": true, "exp": true, "exp2": true, "log": true, "log2": true, "log10": true, "pow": true,
}

var marmotCNames = func() map[string]bool {
	m := map[string]bool{
		"memcpy": true, "memmove": true, "memset": true, "memcmp": true, "bcmp": true,
		"__multi3": true, "__divti3": true, "__modti3": true, "__udivti3": true, "__umodti3": true,
		"__muloti4": true, "__fixsfti": true, "__fixdfti": true, "__fixunssfti": true, "__fixunsdfti": true,
		"__floattisf": true, "__floattidf": true, "__floatuntisf": true, "__floatuntidf": true,
	}
	for k := range marmotMath {
		m[k] = true
	}
	return m
}()

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
