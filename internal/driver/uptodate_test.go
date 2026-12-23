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

// The up-to-date shortcut copies the executable of an earlier build when
// nothing it compiled changed. Its file set must be the one the build
// compiles. Each case builds a program, checks that an unchanged rebuild is
// up to date, changes one input file and checks that the next build
// compiles again and prints the new output. Bug class: a stamp file set
// that drifts from the build's own. Before, go list ran with cgo off for
// the stamp, so a package imported only from a file that imports "C" was
// missing from it, and the go list cache kept a stale list of embedded
// files when a file was added to an embedded directory. A file written
// just before a build can change in the same clock tick as the build's
// read: its size and time do not show the edit, so such files are also
// compared by content.
func TestUpToDateFileSet(t *testing.T) {
	if testing.Short() {
		t.Skip("builds programs several times")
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
	t.Setenv("CGO_ENABLED", "1")
	r := filepath.Join(t.TempDir(), "root")
	privateRoot(t, root, r)
	cases := []struct {
		name   string
		tags   []string
		files  map[string]string
		change map[string]string // files written after the first two builds
		before string
		after  string
		// keepTime: the change keeps each file's size and modification
		// time, as an edit in the same clock tick as the build's read does.
		keepTime bool
		symlink  string // replace this link with a regular file in change
		addFiles []struct{ path, want string }
	}{{
		name: "cgo-only import",
		files: map[string]string{
			"main.go":    "package main\n\n/*\nint twice(int x) { return 2 * x; }\n*/\nimport \"C\"\n\nimport \"example.com/m/msg\"\n\nfunc main() { println(int(C.twice(21)), msg.Word) }\n",
			"msg/msg.go": "package msg\n\nconst Word = \"one\"\n",
		},
		change: map[string]string{"msg/msg.go": "package msg\n\nconst Word = \"two\"\n"}, // the same size
		before: "42 one\n",
		after:  "42 two\n",
	}, {
		name: "tag-selected file",
		tags: []string{"extra"},
		files: map[string]string{
			"main.go":  "package main\n\nvar word = \"none\"\n\nfunc main() { println(word) }\n",
			"extra.go": "//go:build extra\n\npackage main\n\nfunc init() { word = \"one\" }\n",
		},
		change: map[string]string{"extra.go": "//go:build extra\n\npackage main\n\nfunc init() { word = \"two\" }\n"},
		before: "one\n",
		after:  "two\n",
	}, {
		name: "embedded directory",
		files: map[string]string{
			"main.go": `package main

import "embed"

//go:embed static
var static embed.FS

func main() {
	for _, dir := range []string{"static", "static/sub", "static/sub/deep"} {
		ents, _ := static.ReadDir(dir)
		println(len(ents))
	}
}
`,
			"static/sub/deep/a.txt": "a\n",
		},
		before: "1\n1\n1\n",
		change: map[string]string{"static/b.txt": "b\n"},
		after:  "2\n1\n1\n",
		addFiles: []struct{ path, want string }{
			{"static/sub/c.txt", "2\n2\n1\n"},
			{"static/sub/deep/d.txt", "2\n2\n2\n"},
		},
	}, {
		name: "embedded symlink becomes a file",
		files: map[string]string{
			"main.go": `package main

import "embed"

//go:embed static
var static embed.FS

func main() {
	ents, _ := static.ReadDir("static")
	println(len(ents))
}
`,
			"static/a.txt": "a\n",
		},
		symlink: "static/b.txt",
		change:  map[string]string{"static/b.txt": "b\n"},
		before:  "1\n",
		after:   "2\n",
	}, {
		name:     "same size and time",
		files:    map[string]string{"main.go": "package main\n\nfunc main() { println(\"one\") }\n"},
		change:   map[string]string{"main.go": "package main\n\nfunc main() { println(\"two\") }\n"},
		before:   "one\n",
		after:    "two\n",
		keepTime: true,
	}}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := filepath.Join(t.TempDir(), "prog")
			write := func(files map[string]string) {
				t.Helper()
				for name, text := range files {
					p := filepath.Join(src, name)
					if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			write(map[string]string{"go.mod": "module example.com/m\n\ngo 1.24\n"})
			write(c.files)
			if c.symlink != "" {
				if err := os.Symlink("a.txt", filepath.Join(src, c.symlink)); err != nil {
					t.Skipf("cannot create symlink: %v", err)
				}
			}
			out := filepath.Join(filepath.Dir(src), "out")
			build := func(want string) string {
				t.Helper()
				var log bytes.Buffer
				cfg := Config{Root: r, Dir: src, Output: out, Emit: "exe", GC: "precise", OptLevel: "2", Tags: c.tags, Patterns: []string{"."}, Stderr: &log, Verbose: true}
				if _, err := Build(cfg); err != nil {
					t.Fatalf("%v\n%s", err, log.String())
				}
				got, err := exec.Command(out).CombinedOutput()
				if err != nil || string(got) != want {
					t.Fatalf("case %d: the program printed %q (%v), want %q\n%s", i, got, err, want, log.String())
				}
				return log.String()
			}
			first := build(c.before)
			if log := build(c.before); !strings.Contains(log, "up to date") {
				t.Errorf("an unchanged rebuild was not up to date:\n%s\nthe first build:\n%s", log, first)
			}
			times := map[string]time.Time{}
			for name := range c.change {
				if fi, err := os.Stat(filepath.Join(src, name)); err == nil {
					times[name] = fi.ModTime()
				}
			}
			if c.symlink != "" {
				if err := os.Remove(filepath.Join(src, c.symlink)); err != nil {
					t.Fatal(err)
				}
			}
			write(c.change)
			for name, mt := range times {
				if c.keepTime {
					if err := os.Chtimes(filepath.Join(src, name), mt, mt); err != nil {
						t.Fatal(err)
					}
				}
			}
			if log := build(c.after); strings.Contains(log, "up to date") {
				t.Errorf("a build after the change was up to date:\n%s", log)
			}
			for _, add := range c.addFiles {
				write(map[string]string{add.path: "new\n"})
				if log := build(add.want); strings.Contains(log, "up to date") {
					t.Errorf("a build after adding %s was up to date:\n%s", add.path, log)
				}
			}
		})
	}
}
