package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A build with .mgo packages (MARMOT_MGO=1) keeps the stamp and the
// incremental caches, which sign the lowered files by their contents. An
// unchanged rebuild is up to date; an edit of a .mgo file that keeps its
// size and modification time is not missed; a stale NAME.mgo.go on disk
// is replaced by the lowering. Bug class: caches keyed by the stat of
// files that are not on disk as built.
func TestMgoCaches(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program 4 times")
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
	t.Setenv("MARMOT_DAEMON", "0")
	t.Setenv("MARMOT_TIER1", "0")
	t.Setenv("MARMOT_MGO", "1")
	dir := t.TempDir()
	src := filepath.Join(dir, "prog")
	write := func(name, text string) {
		t.Helper()
		p := filepath.Join(src, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/m\n\ngo 1.24\n")
	write("main.go", "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/m/lib\"\n)\n\nfunc main() {\n\tn, err := lib.Twice(\"21\")\n\tfmt.Println(lib.Msg(), n, err)\n}\n")
	lib := "package lib\n\nimport \"strconv\"\n\nfunc Twice(s string) (int, error) {\n\tn := strconv.Atoi(s)?\n\treturn 2 * n, nil\n}\n\nfunc Msg() string { return \"aaa\" }\n"
	write("lib/lib.mgo", lib)
	r := filepath.Join(dir, "root")
	privateRoot(t, root, r)
	out := filepath.Join(dir, "out")
	build := func(want string) string {
		t.Helper()
		var log bytes.Buffer
		cfg := Config{Root: r, Dir: src, Output: out, Emit: "exe", GC: "precise", OptLevel: "2", Patterns: []string{"."}, Stderr: &log, Verbose: true}
		if _, err := Build(cfg); err != nil {
			t.Fatalf("%v\n%s", err, log.String())
		}
		got, err := exec.Command(out).CombinedOutput()
		if err != nil || string(got) != want {
			t.Fatalf("the program printed %q (%v), want %q\n%s", got, err, want, log.String())
		}
		return log.String()
	}
	build("aaa 42 <nil>\n")
	if log := build("aaa 42 <nil>\n"); !strings.Contains(log, "up to date") {
		t.Errorf("an unchanged rebuild was not up to date:\n%s", log)
	}
	// Same size, same modification time: only the contents tell.
	p := filepath.Join(src, "lib", "lib.mgo")
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	write("lib/lib.mgo", strings.Replace(lib, "aaa", "bbb", 1))
	if err := os.Chtimes(p, time.Now(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	build("bbb 42 <nil>\n")
	// A stale output on disk: the lowering replaces it.
	write("lib/lib.mgo.go", "package lib\n\nfunc Twice(s string) (int, error) { return 0, nil }\n\nfunc Msg() string { return \"zzz\" }\n")
	build("bbb 42 <nil>\n")
}
