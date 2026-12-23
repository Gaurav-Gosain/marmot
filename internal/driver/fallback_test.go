package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
)

// A checker reject compiles the function without the decision and warns,
// with the issue page (codegen fallback.go). The warning comes again in
// the next build, because the package is not left in the MLIR cache, and
// MARMOT_PASSCHECK_STRICT=1 fails the build instead. Many rejects print 10
// warnings and a count line. Bug class: a checker that finds a compiler bug
// and stops the user's build, or a fallback that hides it from our runs.
func TestPasscheckFallback(t *testing.T) {
	if testing.Short() {
		t.Skip("builds programs")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	t.Setenv("MARMOT_TIER1", "0")
	t.Setenv("MARMOT_PASSCHECK", "escape")
	dir := t.TempDir()
	src := filepath.Join(dir, "prog")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod": "module fbtest\n\ngo 1.24\n",
		"main.go": "package main\n\nimport \"fmt\"\n\n//go:noinline\nfunc sum(n int) int {\n\ts := make([]int, n)\n" +
			"\tfor i := range s {\n\t\ts[i] = i\n\t}\n\tt := 0\n\tfor _, v := range s {\n\t\tt += v\n\t}\n\treturn t\n}\n\n" +
			"func main() { fmt.Println(sum(10)) }\n",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := filepath.Join(dir, "root")
	privateRoot(t, root, r)
	build := func(out string) (string, error) {
		var log bytes.Buffer
		// Build d checks every function: the packages of the earlier
		// builds must not come from the cache.
		cfg := Config{Root: r, Dir: src, Output: filepath.Join(dir, out), Emit: "exe", GC: "precise", OptLevel: "2", Release: true, NoCache: out == "d", Patterns: []string{"."}, Stderr: &log}
		_, err := Build(cfg)
		return log.String(), err
	}
	const warn = "marmot: warning: the escape checker rejects a stack decision: MARMOT_TEST_PASSCHECK_REJECT in fbtest.sum"

	t.Setenv("MARMOT_TEST_PASSCHECK_REJECT", "fbtest.sum")
	t.Setenv("MARMOT_PASSCHECK_STRICT", "0")
	t.Run("frontend", func(t *testing.T) {
		t.Setenv("MARMOT_FRONTEND", "1")
		var log bytes.Buffer
		_, err := Build(Config{Root: r, Dir: src, Output: filepath.Join(dir, "front.mlir"), Emit: "mlir", GC: "precise", OptLevel: "2", Patterns: []string{"."}, Stderr: &log})
		if err != nil || strings.Count(log.String(), warn) != 1 {
			t.Fatalf("frontend: want one warning, got %v\n%s", err, log.String())
		}
	})
	for _, out := range []string{"a", "b"} {
		log, err := build(out)
		if err != nil {
			t.Fatalf("build %s: %v\n%s", out, err, log)
		}
		if !strings.Contains(log, warn) || !strings.Contains(log, codegen.IssuePage) || strings.Count(log, "marmot: warning:") != 1 {
			t.Fatalf("build %s: want one warning %q with the issue page, got:\n%s", out, warn, log)
		}
		got, err := exec.Command(filepath.Join(dir, out)).CombinedOutput()
		if string(got) != "45\n" || err != nil {
			t.Fatalf("build %s: the program printed %q (%v), want 45", out, got, err)
		}
	}

	t.Setenv("MARMOT_PASSCHECK_STRICT", "1")
	if log, err := build("c"); err == nil || !strings.Contains(err.Error(), "internal error: the escape checker rejects a stack decision") {
		t.Fatalf("strict: want the internal error, got %v\n%s", err, log)
	}

	t.Setenv("MARMOT_PASSCHECK_STRICT", "0")
	t.Setenv("MARMOT_TEST_PASSCHECK_REJECT", "*")
	log, err := build("d")
	if err != nil {
		t.Fatalf("every function: %v\n%s", err, log)
	}
	if n := strings.Count(log, "marmot: warning: the escape checker rejects"); n != fallbackWarnMax || !strings.Contains(log, "more functions. marmot compiles them without these optimizations.") {
		t.Fatalf("every function: want %d warnings and a count line, got %d:\n%s", fallbackWarnMax, n, log)
	}
	if got, err := exec.Command(filepath.Join(dir, "d")).CombinedOutput(); string(got) != "45\n" || err != nil {
		t.Fatalf("every function: the program printed %q (%v), want 45", got, err)
	}
}
