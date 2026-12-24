package main

import (
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run the command in a subprocess so the test sees its table and exit status.
// The fake compiler gives both sides the same binary. Only the run environment
// changes its output. Neither the swap window nor the load wait matters here.
func TestOutputMismatch(t *testing.T) {
	if os.Getenv("PERFCMP_OUTPUT_CHILD") == "1" {
		procRoot = "."
		settle = func() {}
		os.Args = append(os.Args[:1], flag.Args()...)
		main()
		return
	}
	const compiler = `#!/bin/sh
set -eu
if [ "$2" = -h ]; then exit 0; fi
cat > "$3" <<'PROGRAM'
#!/bin/sh
echo "$ANSWER" >> runs
echo common
echo "$ANSWER" >&2
PROGRAM
chmod +x "$3"
`
	for _, tc := range []struct {
		name, b, want string
		skip          bool
	}{
		{"stderr", "second", "second", false},
		{"identical binaries", "second", "second", true},
		{"both wrong", "first", "reference", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			bin := filepath.Join(root, "build", "bin")
			if err := os.MkdirAll(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bin, "marmot"), []byte(compiler), 0o755); err != nil {
				t.Fatal(err)
			}
			if tc.b == "first" {
				dir := filepath.Join(root, "bench", "expected")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("common\nreference\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestOutputMismatch$", "--",
				"-a", root, "-b", root, "-a-env", "ANSWER=first", "-b-env", "ANSWER="+tc.b,
				"-wait=0", "-runs=1", "-modes=dev", "-programs=hello", "-samples=samples")
			if tc.skip {
				cmd.Args = append(cmd.Args, "-skip-identical")
			}
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "PERFCMP_OUTPUT_CHILD=1", "MARMOT_BENCH_GATE=")
			out, err := cmd.CombinedOutput()
			if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != exitFailed {
				t.Fatalf("want exit %d, got %v\n%s", exitFailed, err, out)
			}
			var row string
			for _, line := range strings.Split(string(out), "\n") {
				if strings.HasPrefix(line, "hello ") {
					row = line
				}
			}
			for _, part := range []string{"FAILED", "line 2", "first", tc.want} {
				if !strings.Contains(row, part) {
					t.Errorf("missing %q in row %q", part, row)
				}
			}
			for file, want := range map[string]string{"runs": "first\n" + tc.b + "\n", "samples": ""} {
				if got, err := os.ReadFile(filepath.Join(root, file)); err != nil || string(got) != want {
					t.Errorf("%s = %q, %v, want %q", file, got, err, want)
				}
			}
		})
	}
}
