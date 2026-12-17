// Package csize checks the C runtime (runtime/core) for allocation sizes
// that can wrap: the size argument of os_map, persistent_alloc, malloc or
// realloc must not multiply a variable except through rt_mulsize
// (internal.h), which stops the program when the product does not fit. On
// wasm32, uintptr_t is 32 bits, so a growing table's count times its entry
// size can wrap there and return a smaller block than the code then fills.
// A product of constants (upper-case names, sizeof, numbers) is allowed.
package csize

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// sizeArg is the index of the size argument of each allocator.
var sizeArg = map[string]int{"os_map": 0, "persistent_alloc": 0, "malloc": 0, "realloc": 1}

var (
	callRe  = regexp.MustCompile(`\b(os_map|persistent_alloc|malloc|realloc)\s*\(`)
	castRe  = regexp.MustCompile(`\(\s*(const\s+)?(u?int(8|16|32|64)?_t|uintptr_t|intptr_t|size_t|int|long|unsigned)\s*\)`)
	identRe = regexp.MustCompile(`\b[a-z_][a-z0-9_]*\b`)
	derefRe = regexp.MustCompile(`sizeof\s*\*\s*[A-Za-z_][\w.>-]*`)
	// unaryRe is a * that reads through a pointer: nothing, an open
	// parenthesis or an operator before it.
	unaryRe = regexp.MustCompile(`(^|[(,+\-*/?:])\s*\*`)
)

// args splits the argument list that starts after the open parenthesis at
// s[i:], and returns the arguments and the index after the close.
func args(s string, i int) ([]string, int) {
	depth, start := 0, i
	var out []string
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return append(out, s[start:j]), j + 1
			}
			depth--
		case ',':
			if depth == 0 {
				out = append(out, s[start:j])
				start = j + 1
			}
		}
	}
	return nil, len(s)
}

// strip removes every call of name (with its arguments) from e.
func strip(e, name string) string {
	for {
		k := strings.Index(e, name+"(")
		if k < 0 {
			return e
		}
		_, end := args(e, k+len(name)+1)
		e = e[:k] + "1" + e[end:]
	}
}

// unchecked reports whether the size expression e multiplies a variable
// outside rt_mulsize.
func unchecked(e string) bool {
	e = strip(e, "rt_mulsize")
	e = strip(e, "sizeof")
	e = derefRe.ReplaceAllString(e, "1")
	e = castRe.ReplaceAllString(e, "")
	e = unaryRe.ReplaceAllString(e, "$1")
	if !strings.Contains(e, "*") {
		return false
	}
	return identRe.MatchString(e)
}

// findings returns "line: expression" for each unchecked size in src.
func findings(src string) []string {
	var out []string
	for _, m := range callRe.FindAllStringSubmatchIndex(src, -1) {
		line := strings.Count(src[:m[0]], "\n") + 1
		ls := strings.LastIndex(src[:m[0]], "\n") + 1
		if t := strings.TrimSpace(src[ls:m[0]]); strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") {
			continue
		}
		if prev := strings.TrimRight(src[ls:m[0]], " \t"); strings.HasSuffix(prev, "void") || strings.HasSuffix(prev, "void *") {
			continue // a declaration or definition
		}
		as, _ := args(src, m[1])
		k := sizeArg[src[m[2]:m[3]]]
		if k < len(as) && unchecked(as[k]) {
			out = append(out, strconv.Itoa(line)+": "+strings.TrimSpace(as[k]))
		}
	}
	return out
}

func TestRuntimeSizes(t *testing.T) {
	root, err := filepath.Abs("../../runtime/core")
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(root, "src", "*.c"))
	gpu, _ := filepath.Glob(filepath.Join(root, "gpu", "*.c"))
	files = append(files, gpu...)
	if len(files) < 20 {
		t.Fatalf("found %d C files under %s: did the runtime move?", len(files), root)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range findings(string(b)) {
			t.Errorf("%s:%s: allocation size multiplies a variable; use rt_mulsize", filepath.Base(f), l)
		}
	}
}

// TestRejects pins what the check rejects and accepts.
func TestRejects(t *testing.T) {
	for _, c := range []struct {
		src  string
		want bool
	}{
		{"p = os_map(ncap * sizeof *n);", true},
		{"p = os_map((uintptr_t)ncap * sizeof(finrec));", true},
		{"p = persistent_alloc(c * sizeof *w, 8);", true},
		{"p = realloc(q, cap * sizeof(srel));", true},
		{"p = os_map(nw * 8);", true},
		{"p = os_map(rt_mulsize(ncap, sizeof *n));", false},
		{"p = realloc(q, rt_mulsize(cap, sizeof(srel)));", false},
		{"p = os_map(SM_EXCL_MAX * sizeof *sm_ex);", false},
		{"p = os_map(sizeof(void *) * (PROF_SLOTS + 1));", false},
		{"p = persistent_alloc(sizeof *b, 8);", false},
		{"p = os_map(size + ps);", false},
		{"buf = os_map(*size);", false},
		{"p = os_map(*n * 8);", true},
		{"p = os_map((uintptr_t)parts * 256 * sizeof(uint32_t));", true},
		{"p = os_map(rt_mulsize(parts, 256 * sizeof(uint32_t)));", false},
		{"// os_map(n * 8) in a comment", false},
	} {
		if got := len(findings(c.src)) > 0; got != c.want {
			t.Errorf("%q: rejected %v, want %v", c.src, got, c.want)
		}
	}
}
