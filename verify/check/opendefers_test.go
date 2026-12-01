package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The toy program (two, diamond, chain, early, closure) as marmot emits it.
func TestOpenDefersAccepted(t *testing.T) {
	r, err := CheckOpenDefers("testdata/opendefer.mlir")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range r.bad {
		t.Error(b)
	}
	if r.runners != 5 || r.parents != 5 || r.defers != 14 {
		t.Fatalf("got %d runners, %d functions, %d defers; want 5, 5, 14", r.runners, r.parents, r.defers)
	}
}

// funcText returns the start and end of function name in src.
func funcText(t *testing.T, src, name string) (int, int) {
	i := strings.Index(src, "llvm.func internal @"+name+"(")
	if i < 0 {
		i = strings.Index(src, "llvm.func @"+name+"(")
	}
	if i < 0 {
		t.Fatalf("no function %s", name)
	}
	j := strings.Index(src[i:], "\n  }\n")
	return i, i + j
}

// Each mutant breaks one hypothesis of runner_order; the checker must reject it.
func TestOpenDefersRejected(t *testing.T) {
	b, err := os.ReadFile("testdata/opendefer.mlir")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	inFunc := func(name string, f func(string) string) string {
		i, j := funcText(t, src, name)
		return src[:i] + f(src[i:j]) + src[j:]
	}
	swap := func(s string, pairs ...string) string {
		var r []string
		for k := 0; k < len(pairs); k += 2 {
			r = append(r, pairs[k], pairs[k+1], pairs[k+1], pairs[k])
		}
		return strings.NewReplacer(r...).Replace(s)
	}
	for _, c := range []struct{ why, src, want string }{
		{"runner tests the lowest bit first",
			inFunc("main.chain$opendefer1", func(s string) string {
				return swap(s, "(8 : i8)", "(1 : i8)", "(-9 : i8)", "(-2 : i8)", "(4 : i8)", "(2 : i8)", "(-5 : i8)", "(-3 : i8)")
			}), "tested after a lower bit"},
		{"runner clears the bit after the call",
			inFunc("main.chain$opendefer1", func(s string) string {
				st := "    llvm.store %v86, %v2 {alignment = 8 : i64} : i8, !llvm.ptr\n"
				call := "    llvm.call @main.a() : () -> ()\n"
				if !strings.Contains(s, st+"    %v87") {
					t.Fatal("chain runner: the clear of bit 1 is not where the mutant expects it")
				}
				s = strings.Replace(s, st, "", 1)
				return strings.Replace(s, call, call+st, 1)
			}), "runs before the tested bit"},
		{"runner clears another bit than it tests",
			inFunc("main.chain$opendefer1", func(s string) string {
				return strings.Replace(s, "(-5 : i8)", "(-3 : i8)", 1)
			}), "is followed by a clear of bit"},
		{"exit sequence runs a defer without clearing it",
			inFunc("main.chain", func(s string) string {
				return strings.Replace(s, "    llvm.store %v106, %v1 {alignment = 8 : i64} : i8, !llvm.ptr\n", "", 1)
			}), "runs before the tested bit 4 is cleared"},
		{"exit sequence runs a defer twice",
			inFunc("main.two", func(s string) string {
				call := "    llvm.call @main.a() : () -> ()\n"
				return strings.Replace(s, call, call+call, 1)
			}), "no bit cleared for it"},
		{"exit sequence skips a pending defer",
			inFunc("main.two", func(s string) string {
				i := strings.Index(s, "llvm.call @main.a()")
				if i < 0 {
					t.Fatal("two: no call of a")
				}
				// drop the clear of bit 1 and the call of a on the exit path
				k := strings.LastIndex(s[:i], "    llvm.store ")
				e := i + strings.Index(s[i:], "\n") + 1
				return s[:k] + s[e:]
			}), "pending"},
	} {
		p := filepath.Join(t.TempDir(), "m.mlir")
		if err := os.WriteFile(p, []byte(c.src), 0o644); err != nil {
			t.Fatal(err)
		}
		r, err := CheckOpenDefers(p)
		if err != nil {
			t.Fatalf("%s: %v", c.why, err)
		}
		found := false
		for _, b := range r.bad {
			found = found || strings.Contains(b, c.want)
		}
		if !found {
			t.Errorf("%s: not rejected (want %q), got %q", c.why, c.want, r.bad)
		}
	}
}
