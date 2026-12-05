package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestVersionLess(t *testing.T) {
	for _, c := range []struct {
		a, b string
		less bool
	}{{"27.2", "27.2.1", true}, {"27.2.1", "27.2", false}, {"11.0", "27.2", true}, {"27.2", "11.0", false}, {"27.2", "27.2", false}, {"10.15", "11.0", true}} {
		if got := versionLess(c.a, c.b); got != c.less {
			t.Errorf("versionLess(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestMacOSVersionMin(t *testing.T) {
	for macros, want := range map[string]string{
		"#define __ENVIRONMENT_MAC_OS_X_VERSION_MIN_REQUIRED__ 270200\n":                     "27.2",
		"#define __STDC__ 1\n#define __ENVIRONMENT_MAC_OS_X_VERSION_MIN_REQUIRED__ 270201\n": "27.2.1",
		"#define __ENVIRONMENT_MAC_OS_X_VERSION_MIN_REQUIRED__ 101500\n":                     "10.15",
		"#define __ENVIRONMENT_MAC_OS_X_VERSION_MIN_REQUIRED__ 110000\n":                     "11.0",
		"#define __ENVIRONMENT_MAC_OS_X_VERSION_MIN_REQUIRED__ 1090\n":                       "10.9",
		"#define __linux__ 1\n": "",
	} {
		if got := macOSVersionMin(macros); got != want {
			t.Errorf("macOSVersionMin(%q) = %q, want %q", macros, got, want)
		}
	}
}

// TestDarwinObjectsMatchLink builds a program on macOS in each mode and
// checks that no object of the build records a newer macOS version than the
// executable was linked for: ld warns once per such object (-release objects
// for 27.2.1 in a 27.2 link printed about 150 warnings per test binary).
func TestDarwinObjectsMatchLink(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS host only")
	}
	if testing.Short() {
		t.Skip("builds a program")
	}
	if _, err := exec.LookPath("otool"); err != nil {
		t.Skip("no otool")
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
	src := filepath.Join(t.TempDir(), "prog")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"go.mod":  "module example.com/macver\n\ngo 1.24\n",
		"main.go": "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"hello\") }\n",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"dev", "O2", "release"} {
		t.Run(mode, func(t *testing.T) {
			tmp := t.TempDir() // the work directory goes here (-work keeps it)
			t.Setenv("TMPDIR", tmp)
			out := filepath.Join(src, "p-"+mode)
			cfg := Config{Root: root, Dir: src, Output: out, OptLevel: "2", Emit: "exe", GC: "precise", Dialect: "llvm",
				Patterns: []string{"."}, Stderr: os.Stderr, Work: true, NoCache: true}
			switch mode {
			case "O2":
				cfg.OptSet = true
			case "release":
				cfg.OptLevel, cfg.Dialect, cfg.Release = "3", "go", true
			}
			if _, err := Build(cfg); err != nil {
				t.Fatal(err)
			}
			link := minOS(t, out)
			objs, _ := filepath.Glob(filepath.Join(tmp, "marmot-*", "*.o"))
			if len(objs) == 0 {
				t.Fatal("no objects in the work directory")
			}
			for _, o := range objs {
				if v := minOS(t, o); versionLess(link, v) {
					t.Errorf("%s: built for macOS %s, newer than the link's %s (ld warns)", filepath.Base(o), v, link)
				}
			}
		})
	}
}

// versionLess reports whether dotted version a is below b (27.2 < 27.2.1).
func versionLess(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(as), len(bs)); i++ {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

// minOS is the minos of a Mach-O file's LC_BUILD_VERSION.
func minOS(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.Command("otool", "-l", path).Output()
	if err != nil {
		t.Fatalf("otool -l %s: %v", path, err)
	}
	inBuild := false
	for line := range strings.SplitSeq(string(out), "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 2 && f[0] == "cmd":
			inBuild = f[1] == "LC_BUILD_VERSION"
		case inBuild && len(f) == 2 && f[0] == "minos":
			return f[1]
		}
	}
	t.Fatalf("%s: no LC_BUILD_VERSION", path)
	return ""
}
