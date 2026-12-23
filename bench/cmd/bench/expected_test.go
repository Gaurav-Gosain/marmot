package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Exercise the real filters and exit paths with a fake stock compiler.
// The second run can print identical bytes and still fail.
func TestUpdateExpectedVersion(t *testing.T) {
	if os.Getenv("BENCH_EXPECTED_CHILD") == "1" {
		os.Args = []string{"bench", "-update-expected"}
		if filter := os.Getenv("BENCH_FILTER"); filter != "" {
			os.Args = append(os.Args, filter)
		}
		main()
		return
	}
	const compiler = `#!/bin/sh
set -eu
if [ "$1" = env ]; then echo go1.28; exit 0; fi
if [ "$4" = ./bench/programs/b ] && [ "$FAIL" = build ]; then exit 1; fi
printf '#!/bin/sh\necho new\n' > "$3"
if [ "$4" = ./bench/programs/b ] && [ "$FAIL" = rerun ]; then
	printf 'if [ -f "$0.ran" ]; then exit 1; fi\n: > "$0.ran"\n' >> "$3"
fi
/bin/chmod +x "$3"
`
	for _, c := range []struct {
		name, filter, fail string
		wantErr            bool
		version, a, b      string
	}{
		{"full", "", "", false, "go1.28", "new", "new"},
		{"program", "-programs=a", "", false, "go1.27", "new", "old"},
		{"tier", "-tiers=nostd", "", false, "go1.27", "new", "old"},
		{"empty", "-programs=none", "", true, "go1.27", "old", "old"},
		{"build", "", "build", true, "go1.27", "old", "old"},
		{"rerun", "", "rerun", true, "go1.27", "old", "old"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{
				"go.mod": "module test\n", "bin/go": compiler,
				"bench/programs/a/main.go": "package main\n",
				"bench/programs/b/main.go": "package main\nimport _ \"fmt\"\n",
				"bench/expected/VERSION":   "go1.27\n",
				"bench/expected/a.txt":     "old\n", "bench/expected/b.txt": "old\n",
			})
			if err := os.Chmod(filepath.Join(dir, "bin/go"), 0o755); err != nil {
				t.Fatal(err)
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(exe, "-test.run=^TestUpdateExpectedVersion$")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin"), "BENCH_EXPECTED_CHILD=1", "BENCH_FILTER="+c.filter, "FAIL="+c.fail)
			if out, err := cmd.CombinedOutput(); (err != nil) != c.wantErr {
				t.Errorf("update returned %v, want error %v\n%s", err, c.wantErr, out)
			}
			for name, want := range map[string]string{"VERSION": c.version, "a.txt": c.a, "b.txt": c.b} {
				got, err := os.ReadFile(filepath.Join(dir, "bench/expected", name))
				if err != nil || string(got) != want+"\n" {
					t.Errorf("%s = %q, %v, want %q", name, got, err, want)
				}
			}
		})
	}
}
