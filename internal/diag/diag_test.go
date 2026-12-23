package diag

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	env := func(kv ...string) Env {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	cases := []struct {
		name  string
		json  bool
		color string
		env   Env
		tty   bool
		mode  Mode
		col   bool
	}{
		{"pipe", false, "auto", env(), false, ModePlain, false},
		{"tty", false, "auto", env(), true, ModeHuman, true},
		{"tty no color", false, "auto", env("NO_COLOR", "1"), true, ModeHuman, false},
		{"tty never", false, "never", env(), true, ModeHuman, false},
		{"forced human", false, "always", env("MARMOT_OUTPUT", "human"), false, ModeHuman, true},
		{"flag", true, "auto", env(), true, ModeJSON, false},
		{"env json", false, "auto", env("MARMOT_OUTPUT", "json"), true, ModeJSON, false},
		{"agent", false, "auto", env("CLAUDECODE", "1"), true, ModeJSON, false},
		{"agent off", false, "auto", env("CLAUDECODE", "0"), false, ModePlain, false},
		{"agent overridden", false, "auto", env("CLAUDECODE", "1", "MARMOT_OUTPUT", "plain"), true, ModePlain, false},
	}
	for _, c := range cases {
		s := Resolve(c.json, c.color, c.env, c.tty)
		if s.Mode != c.mode || s.Color != c.col {
			t.Errorf("%s: got mode %d color %v, want %d %v", c.name, s.Mode, s.Color, c.mode, c.col)
		}
	}
}

func TestClassify(t *testing.T) {
	for msg, want := range map[string]string{
		"undefined: x":                                        CodeUndefined,
		`"os" imported and not used`:                          CodeUnusedImport,
		`"math/rand" imported as r and not used`:              CodeUnusedImport,
		"declared and not used: v":                            CodeUnusedVar,
		"expected ';', found 'EOF'":                           CodeSyntax,
		"missing return":                                      CodeMissingReturn,
		"x.f undefined (type T has no field or method f)":     CodeNoFieldMethod,
		"marmot-backend failed: signal: abort trap\nLLVM ERR": CodeInternal,
		"LLVM ERROR: unsupported relocation type":             CodeInternal,
		"internal error: no lowering for builtin x in cgo":    CodeInternal,
		"p.go:1:1: p.f: internal error: no lowering for x":    CodeInternal,
		"plugin mode is not supported":                        CodeUnsupported,
		"cgo: no C target for plan9/386":                      CodeSetup,
		"cgo: cross compiling C for linux/arm64 needs its headers: run marmot sysroot add linux/arm64 (or set MARMOT_SYSROOT to a copy of the target's root)": CodeSetup,
		"cgo: -static needs the musl sysroot: run marmot sysroot add -libc musl linux/amd64":                                                                  CodeSetup,
		"-race: /x/race.o is missing; run make -C runtime/core race":                                                                                          CodeSetup,
		"no sysroot for linux/riscv64 (supported: linux/amd64, linux/arm64)":                                                                                  CodeSetup,
		"something new": CodeOther,
	} {
		if got := Classify(msg); got != want {
			t.Errorf("Classify(%q) = %s, want %s", msg, got, want)
		}
	}
}

func TestClosest(t *testing.T) {
	for _, c := range []struct{ name, want string }{
		{"Printn", "Println"},
		{"Sprintf", ""}, // exact match is not a suggestion
		{"printf", "Printf"},
		{"Xyzzy", ""},
	} {
		got := closest(c.name, []string{"Print", "Println", "Printf", "Sprintf"})
		if got != c.want {
			t.Errorf("closest(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestApplyFixes applies the fixes of the multi case to a copy and checks
// the result.
func TestApplyFixes(t *testing.T) {
	dir := t.TempDir()
	src, _ := os.ReadFile("testdata/multi/main.go")
	text, _ := os.ReadFile("testdata/multi/err.txt")
	path := filepath.Join(dir, "main.go")
	os.WriteFile(path, src, 0o644)
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n"), 0o644)
	ds := Process(string(text), NewSources(), Options{Dir: dir})
	applied, err := ApplyFixes(ds, map[string]bool{CodeUnusedImport: true, CodeUndefined: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 3 {
		t.Errorf("applied %d fixes, want 3: %+v", len(applied), applied)
	}
	got, _ := os.ReadFile(path)
	want := `package main

import (
	"fmt"
	"strings"
)

func add(a, b int) int {
	return a + b
}

func main() {
	count := 3
	fmt.Println(add(1, "two"))
	fmt.Println("x")
	x := strings.ToUpper("a")
	return 1
}
`
	if string(got) != want {
		t.Errorf("fixed file:\n%s\nwant:\n%s", got, want)
	}
}

func TestFromTextInternal(t *testing.T) {
	ds := FromText("marmot-backend failed: signal: abort trap\nLLVM ERROR: bad\nin function main.f\n", "/x")
	if len(ds) != 1 || ds[0].Code != CodeInternal || len(ds[0].Notes) != 2 {
		t.Fatalf("got %+v", ds)
	}
}

func TestParseTestOutput(t *testing.T) {
	out := `=== RUN   TestAdd
    a_test.go:7: Add(2, 2) = 0, want 4
--- FAIL: TestAdd (0.01s)
=== RUN   TestOK
--- PASS: TestOK (0.00s)
=== RUN   TestSub
=== RUN   TestSub/zero
    a_test.go:16: bad
        got: -1
        want: 1
--- FAIL: TestSub (0.00s)
    --- FAIL: TestSub/zero (0.00s)
=== RUN   TestBoom
panic: boom [recovered]
	panic: boom

goroutine 5 [running]:
tt.TestBoom(...)
	/src/tt/a_test.go:30 +0x1c
FAIL
`
	ts := ParseTestOutput(strings.NewReader(out), "tt", "/src/tt", nil)
	got := map[string]TestResult{}
	for _, r := range ts {
		got[r.Name] = r
	}
	if r := got["TestAdd"]; r.Status != "fail" || r.Line != 7 || r.File != "/src/tt/a_test.go" || r.DurationMs != 10 {
		t.Errorf("TestAdd: %+v", r)
	}
	if r := got["TestOK"]; r.Status != "pass" {
		t.Errorf("TestOK: %+v", r)
	}
	if r := got["TestSub/zero"]; r.Message != "bad\ngot: -1\nwant: 1" {
		t.Errorf("TestSub/zero message %q", r.Message)
	}
	if r := got["TestBoom"]; r.Status != "fail" || r.Message != "boom [recovered]" || r.Line != 30 {
		t.Errorf("TestBoom: %+v", r)
	}
	ds := TestDiagnostics(ts)
	if len(ds) != 3 {
		t.Errorf("%d diagnostics, want 3 (TestSub folds into its subtest)", len(ds))
	}
}

func TestInternalError(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	raw := "marmot-backend failed: signal: abort trap\nLLVM ERROR: Cannot select: intrinsic %llvm.foo\nIn function: main.main\nStack dump:\n0. Program arguments: marmot-backend -O2\n"
	var b strings.Builder
	r := &Reporter{Mode: ModeHuman, W: &b, Dir: dir, Command: "build", Version: "test"}
	if code := r.Fail(errorString(raw)); code != 1 {
		t.Fatalf("exit %d", code)
	}
	out := b.String()
	if strings.Contains(out, "Stack dump") || strings.Contains(out, "LLVM ERROR") {
		t.Errorf("raw tool output on screen:\n%s", out)
	}
	if !strings.Contains(out, "internal compiler error in marmot-backend") || !strings.Contains(out, "while compiling main.main") {
		t.Errorf("missing summary:\n%s", out)
	}
	_, after, ok := strings.Cut(out, "report bundle: ")
	if !ok {
		t.Fatalf("no bundle:\n%s", out)
	}
	bundle := strings.TrimSpace(strings.SplitN(after, "\n", 2)[0])
	defer os.RemoveAll(bundle)
	if data, err := os.ReadFile(filepath.Join(bundle, "error.txt")); err != nil || string(data) != raw {
		t.Errorf("bundle error.txt: %v %q", err, data)
	}
	if _, err := os.Stat(filepath.Join(bundle, "src", "main.go")); err != nil {
		t.Errorf("bundle has no source: %v", err)
	}
}

func TestLinkError(t *testing.T) {
	raw := "clang failed: exit status 1\nUndefined symbols for architecture arm64:\n  \"_crypto/internal/foo.bar\", referenced from:\n      _main.main in m000.o\nld: symbol(s) not found for architecture arm64\n"
	var b strings.Builder
	r := &Reporter{Mode: ModeJSON, W: &b, Dir: t.TempDir(), Command: "build"}
	r.Fail(errorString(raw))
	if !strings.Contains(b.String(), `"code":"M0018"`) || !strings.Contains(b.String(), "crypto/internal/foo.bar") {
		t.Errorf("link error not reported:\n%s", b.String())
	}
}

// TestLinkErrors gives the failure text of each linker: every one is a
// link error (M0018) that names the symbols, never an internal error.
func TestLinkErrors(t *testing.T) {
	for _, c := range []struct {
		name, raw string
		want      []string // in the JSON output
		bundle    bool     // a C symbol: a marmot bug with a bundle
	}{
		{"ld.lld", "clang failed: exit status 1\n" +
			"ld.lld: error: undefined symbol: floorf\n" +
			">>> referenced by raster_floating.go:14 (/m/golang.org/x/image@v0.47.0/vector/raster_floating.go:14)\n" +
			">>>               /tmp/marmot-1/m142.o:(golang.org/x/image/vector.(*Rasterizer).floatingLineTo%base)\n" +
			"\n" +
			"ld.lld: error: undefined symbol: ceilf\n" +
			">>> referenced by raster_floating.go:15 (/m/golang.org/x/image@v0.47.0/vector/raster_floating.go:15)\n" +
			">>>               /tmp/marmot-1/m142.o:(golang.org/x/image/vector.(*Rasterizer).floatingLineTo%base)\n" +
			"clang: error: linker command failed with exit code 1 (use -v to see invocation)\n",
			[]string{`"code":"M0018"`, "2 undefined symbols: ceilf, floorf", `"line":14`, "raster_floating.go", "references floorf", "references ceilf", "marmot calls C functions that it does not link (ceilf, floorf)"}, true},
		{"wasm-ld", "wasm-ld failed: exit status 1\n" +
			"wasm-ld: error: /tmp/marmot-1/m003.o: undefined symbol: fmaf\n",
			[]string{`"code":"M0018"`, "undefined symbol: fmaf"}, true},
		{"GNU ld", "clang failed: exit status 1\n" +
			"/usr/bin/ld: /tmp/marmot-1/m000.o: in function `main.main':\n" +
			"/src/p/main.go:7: undefined reference to `p/q.Missing'\n" +
			"clang: error: linker command failed with exit code 1 (use -v to see invocation)\n",
			[]string{`"code":"M0018"`, "undefined symbol: p/q.Missing", `"line":7`, "references p/q.Missing", "has no marmot implementation"}, false},
		{"ld64", "clang failed: exit status 1\nUndefined symbols for architecture arm64:\n  \"_crypto/internal/foo.bar\", referenced from:\n      _main.main in m000.o\nld: symbol(s) not found for architecture arm64\n",
			[]string{`"code":"M0018"`, "crypto/internal/foo.bar"}, false},
		{"duplicate", "clang failed: exit status 1\n" +
			"ld.lld: error: duplicate symbol: rt_memmove\n" +
			">>> defined at m001.o\n" +
			">>> defined at librtcore.a(mem.o)\n" +
			"clang: error: linker command failed with exit code 1 (use -v to see invocation)\n",
			[]string{`"code":"M0018"`, "duplicate symbol: rt_memmove", "two object files define the same symbol"}, false},
		{"cgo library", "clang failed: exit status 1\n" +
			"ld.lld: error: undefined symbol: SDL_Init\n" +
			">>> referenced by main.go:9 (/src/game/main.go:9)\n" +
			">>>               /tmp/marmot-1/m000.o:(main.main)\n" +
			"clang: error: linker command failed with exit code 1 (use -v to see invocation)\n",
			[]string{`"code":"M0018"`, "undefined symbol: SDL_Init", `"line":9`, "#cgo LDFLAGS: -lNAME"}, false},
		{"no symbol", "clang failed: exit status 1\nclang: error: linker command failed with exit code 1 (use -v to see invocation)\n",
			[]string{`"code":"M0018"`, `"message":"link failed"`}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var b strings.Builder
			r := &Reporter{Mode: ModeJSON, W: &b, Dir: t.TempDir(), Command: "build"}
			r.Fail(errorString(c.raw))
			out := b.String()
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("no %q in:\n%s", w, out)
				}
			}
			if strings.Contains(out, "M0019") || strings.Contains(out, "internal compiler error") {
				t.Errorf("a link failure is reported as an internal error:\n%s", out)
			}
			if got := strings.Contains(out, `"bundle":`); got != c.bundle {
				t.Errorf("bundle %v, want %v:\n%s", got, c.bundle, out)
			}
			if strings.Count(out, `"code":"M0018"`) != 1 {
				t.Errorf("want one link diagnostic:\n%s", out)
			}
		})
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }

func TestShortenMessage(t *testing.T) {
	long := "cannot use m (variable of type map[string]func(ctx context.Context, req *http.Request) (map[string][]int, error)) as map[string]func(ctx context.Context, req *http.Request) (map[string][]string, error) value in assignment"
	d := Diagnostic{Message: long}
	shortenMessage(&d)
	if d.FullMessage != long || len(d.Message) >= len(long) || !strings.Contains(d.Message, "(...)") {
		t.Errorf("not shortened: %q", d.Message)
	}
}

func TestFormatFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	src := "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tstrings := []string{\"a\"}\n\tfmt.Println(filepath.Join(\"a\",\"b\"), strings)\n}\n"
	os.WriteFile(path, []byte(src), 0o644)
	got, err := NewSources().FormatFile(path, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := "package main\n\nimport (\n\t\"fmt\"\n\t\"path/filepath\"\n)\n\nfunc main() {\n\tstrings := []string{\"a\"}\n\tfmt.Println(filepath.Join(\"a\", \"b\"), strings)\n}\n"
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCheckDiagnostic(t *testing.T) {
	var b strings.Builder
	d := Diagnostic{Kind: "diagnostic", Severity: Warning, Code: CodeLint, Message: "strings.Title is deprecated", Check: "lint", Analyzer: "SA1019"}
	(&Human{W: &b, Style: Plain}).Render([]Diagnostic{d})
	out := b.String()
	for _, want := range []string{"warning[M0101]: strings.Title is deprecated", "= note: reported by check `lint`, analyzer `SA1019`", "1 warning"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// an analyzer named as its check is said once
	b.Reset()
	d = Diagnostic{Kind: "diagnostic", Severity: Note, Code: CodeVerify, Message: "x", Check: "verify", Analyzer: "verify"}
	(&Human{W: &b, Style: Plain}).Render([]Diagnostic{d})
	if out := b.String(); !strings.Contains(out, "= note: reported by check `verify`\n") {
		t.Errorf("want the check alone in:\n%s", out)
	}
	if Lookup("M0105") == nil || len(AllCodes()) < 39 {
		t.Errorf("check codes not listed: %d codes", len(AllCodes()))
	}
}
