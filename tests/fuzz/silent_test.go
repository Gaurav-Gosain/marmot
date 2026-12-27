package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A broken interpreter fails the run: runInterp marks a load error, which the
// main loop counts as a failure, never as "interp only".
func TestRunInterpLoadError(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "interp")
	os.WriteFile(fake, []byte("#!/bin/sh\necho 'interp: cannot load runtime' >&2\nexit 2\n"), 0o755)
	rn := &runner{interp: fake, std: dir}
	r := rn.runInterp(context.Background(), dir, filepath.Join(dir, "p.go"), outcome{code: 0, ok: true})
	if !r.load || r.why == "" {
		t.Errorf("runInterp with a broken interpreter = %+v, want a load error", r)
	}
	// A program that panics exits 2 too: that is a difference, not a load error.
	os.WriteFile(fake, []byte("#!/bin/sh\necho 'panic: x' >&2\nexit 2\n"), 0o755)
	if r := rn.runInterp(context.Background(), dir, filepath.Join(dir, "p.go"), outcome{code: 0, ok: true}); r.load {
		t.Errorf("runInterp with a panic = %+v, want no load error", r)
	}
}

// A program whose stock Go run times out was not compared: check counts it in refFails,
// and the run fails.
func TestRefTimeoutCounted(t *testing.T) {
	root, _ := filepath.Abs("../..")
	rn := &runner{root: root, work: t.TempDir()}
	// select {} would end at once: the runtime reports the deadlock.
	result := rn.check(context.Background(), "package main\n\nimport \"time\"\n\nfunc main() { time.Sleep(time.Hour) }\n", nil)
	if result.id.category != "" || rn.refFails != 1 || rn.goFails != 0 {
		t.Errorf("check of a program that never ends: why %q, refFails %d, goFails %d; want refFails 1", result.why, rn.refFails, rn.goFails)
	}
}

// An empty -file is still the requested program. Check the copy saved
// before the build, even when no compiler is available.
func TestEmptyFile(t *testing.T) {
	if os.Getenv("FUZZ_EMPTY_FILE_CHILD") == "1" {
		os.Args = []string{"fuzz", "-file", "empty.go", "-keep", "-seed", "7"}
		main()
		return
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "build", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"empty.go", "build/bin/marmot"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestEmptyFile$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "FUZZ_EMPTY_FILE_CHILD=1", "PATH="+dir)
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 {
		t.Fatalf("empty file: %v, want exit 1: %s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, ".work", "fuzz", "seed7.go"))
	if err != nil || len(b) != 0 {
		t.Fatalf("saved input: %d bytes, %v, want the empty file", len(b), err)
	}
}

// A missing compiler makes every rerun fail before code generation.
func TestCauseNoPassingSwitch(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	rn := runner{root: root, work: dir, marmot: filepath.Join(dir, "missing")}
	got := rn.cause("package main\nfunc main() {}\n", mode{})
	if got != "No single switch made the program pass." {
		t.Errorf("unexpected verdict for failed reruns: %q", got)
	}
}

func TestInterpUnavailable(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "interp")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexec sleep 30\n"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, bin, reason string
		timeout           time.Duration
	}{
		{"launch", filepath.Join(dir, "absent-interp"), "absent-interp", 0},
		{"timeout", fake, "timeout", 20 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rn := runner{root: root, work: dir, interp: tc.bin, interpTimeout: tc.timeout, marmot: filepath.Join(dir, "absent-marmot")}
			result := rn.check(context.Background(), "package main\nfunc main() {}\n", []mode{{}})
			ir, detail, why := result.ir, result.detail, result.why
			if ir.ran || ir.load || ir.why != "" || !strings.Contains(ir.unavailable, tc.reason) || !strings.Contains(detail, tc.reason) {
				t.Errorf("missing comparison reported as %+v, log %q", ir, detail)
			}
			if !strings.HasPrefix(why, "compile error: ") || result.id.side != "" {
				t.Errorf("expected an unclassified compiler failure, got %q", why)
			}
		})
	}
}

// Run the CLI with two small stand-ins. The reference rejects a missing
// brace. The compiler reports a different diagnostic without println(2).
// With an intermittent failure it changes only on the second build.
func TestFailureArtifacts(t *testing.T) {
	if os.Getenv("FUZZ_FAILURE_CHILD") == "1" {
		os.Args = []string{"fuzz", "-file", "input.go", "-seed", "8", "-modes", "release", "-cause=false", "-mem=false", "-stress"}
		if replay := os.Getenv("REPLAY_INPUT"); replay != "" {
			os.Args[2] = replay
			os.Args = append(os.Args, "-shrink=false")
		}
		main()
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"stable", "intermittent", "replay", "save error"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "build", "bin"), 0o755); err != nil {
				t.Fatal(err)
			}
			write := func(name, data string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			write("input.go", pairSource)
			write("go", `#!/bin/sh
if [ "$1" = version ]; then echo 'go version test'; exit; fi
grep -q '^}' "$4" || exit 1
printf '#!/bin/sh\nexit 0\n' > "$3"
chmod +x "$3"
`)
			write("build/bin/marmot", `#!/bin/sh
if [ "$1" = version ]; then echo 'marmot test'; exit; fi
echo build >> calls
if [ "$SCENARIO" = "save error" ]; then
	mv .work/fuzz .work/first
	touch .work/fuzz
fi
if ! grep -q 'println(2)' "$5" ||
   { [ "$SCENARIO" = intermittent ] && [ "$(wc -l < calls)" -eq 2 ]; } ||
   { [ "$SCENARIO" = replay ] && [ -f reduced ]; }; then
	echo "$5:1:3: unknown type 4" >&2
elif grep -q 'println(1)' "$5"; then
	echo "$5:72:8: bad operand 0xf" >&2
else
	touch reduced
	echo 'input.go:5: bad operand -3' >&2
fi
exit 1
`)
			cmd := exec.Command(exe, "-test.run=^TestFailureArtifacts$")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "FUZZ_FAILURE_CHILD=1", "SCENARIO="+scenario, "PATH="+dir+":"+os.Getenv("PATH"))
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || !strings.Contains(string(out), "1 programs, 1 differences") {
				t.Fatalf("expected one difference and exit 1, got %v: %s", err, out)
			}
			if scenario == "save error" {
				calls, err := os.ReadFile(filepath.Join(dir, "calls"))
				if err != nil || string(calls) != "build\n" || !strings.Contains(string(out), "Cannot save the original") {
					t.Fatalf("expected no reduction after a save error, got %q, %v: %s", calls, err, out)
				}
				return
			}
			line := firstLine(string(out))
			if !strings.HasPrefix(line, "FAIL seed 8: release: compile error:") ||
				strings.Contains(line, "intermittent failure") != (scenario == "intermittent") ||
				strings.Contains(line, "replay did not reproduce") != (scenario == "replay") {
				t.Errorf("unexpected verdict %q", line)
			}
			_, path, ok := strings.Cut(string(out), "  program: ")
			base, _, found := strings.Cut(path, ".go (")
			if !ok || !found || filepath.Base(base) != "fail_seed8" {
				t.Fatalf("missing program path in %q", out)
			}
			read := func(suffix string) string {
				t.Helper()
				data, err := os.ReadFile(base + suffix)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			want := strings.Replace(pairSource, "\tprintln(1)\n", "", 1)
			if scenario == "intermittent" {
				want = pairSource
			}
			if read(".orig.go") != pairSource || read(".go") != want {
				t.Error("incorrect saved sources")
			}
			log := read(".log")
			for _, key := range []string{"seed 8", "-mem=false", "mode release", "MARMOT_GCSTRESS=1", "go version test", "marmot test"} {
				if !strings.Contains(log, key) {
					t.Errorf("missing %q in log:\n%s", key, log)
				}
			}
			if scenario == "stable" {
				again := exec.Command(exe, "-test.run=^TestFailureArtifacts$")
				again.Dir = dir
				again.Env = append(cmd.Env, "REPLAY_INPUT="+base+".go")
				out, err := again.CombinedOutput()
				if again.ProcessState == nil || again.ProcessState.ExitCode() != 1 || !strings.Contains(string(out), base+"_1.go (") {
					t.Fatalf("expected a fresh path for the replay, got %v: %s", err, out)
				}
				if read(".orig.go") != pairSource || read(".go") != want || read(".log") != log || read("_1.orig.go") != want {
					t.Fatal("replay changed a saved failure or saved the wrong original")
				}
			}
		})
	}
}

func TestSaveSeedSkipsPartialFailures(t *testing.T) {
	stem := filepath.Join(t.TempDir(), "fail_seed1")
	for _, suffix := range []string{".orig.go", "_1.go", "_2.log"} {
		if err := os.WriteFile(stem+suffix, []byte("previous"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	base, err := saveSeed(stem, ".orig.go", pairSource, ".go", ".log")
	if err != nil || base != stem+"_3" {
		t.Fatalf("expected a fresh failure, got %q, %v", base, err)
	}
}

// The second compiler deliberately returns its first binary. The edit
// must be visible to the reference run and survive in the failure ID.
func TestDevEdit(t *testing.T) {
	t.Setenv("MARMOT_USER_PART", "0")
	dir := t.TempDir()
	modes, err := parseModes("dev-edit")
	if err != nil {
		t.Fatal(err)
	}
	const fake = `#!/bin/sh
set -eu
test "$4" = -buildvcs=false && test "$5" = . && test -s go.mod && test "$GOWORK" = off || exit 2
stage=before
if grep -q 'tier1 edit' p.go; then stage=init; fi
if grep -q 'tier1 instance' p.go; then
	stage=instance
	if test -f helper/helper.go && grep -q 'x - line' helper/helper.go; then
		stage=helper
		if test -z "$(head -1 helper/helper.go)" && test -z "$(head -1 p.go)"; then stage=line; fi
	fi
	if test -f "../seen-${0##*/}-$stage"; then stage=unchanged; fi
	touch "../seen-${0##*/}-$stage"
fi
echo "${0##*/} $stage $MARMOT_TIER1" >> "$CALLS"
printf '#!/bin/sh\n' > "$3"
if [ "${0##*/}" = go ] && [ "$stage" = "$STALE" ]; then echo 'echo changed' >> "$3"; fi
chmod +x "$3"
`
	for _, name := range []string{"go", "marmot"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(fake), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MARMOT_TIER1", "0")
	for stage, name := range map[string]string{"init": "init edit", "instance": "instance edit", "unchanged": "unchanged rebuild", "helper": "helper edit", "line": "line edit"} {
		t.Run(stage, func(t *testing.T) {
			versions := []string{"before", "init", "instance", "unchanged"}
			if stage == "helper" || stage == "line" {
				t.Setenv("MARMOT_USER_PART", "1")
				versions = []string{"before", "init", "instance", "helper", "line", "unchanged"}
			}
			t.Setenv("STALE", stage)
			root := t.TempDir()
			record := filepath.Join(root, "calls")
			t.Setenv("CALLS", record)
			rn := runner{root: root, work: root, mroot: root, marmot: filepath.Join(dir, "marmot")}
			c := rn.check(context.Background(), "package main\nfunc main() {}\n", modes)
			if !c.differs() || c.id.edit != name || c.id.mode != "dev-edit" {
				t.Fatalf("missed the stale binary: %+v", c)
			}
			calls, err := os.ReadFile(record)
			if err != nil {
				t.Fatal(err)
			}
			var want string
			for _, version := range versions {
				want += "go " + version + " 0\nmarmot " + version + " sync\n"
				if version == stage {
					break
				}
			}
			if string(calls) != want {
				t.Fatalf("got %q, want %q", calls, want)
			}
		})
	}
}

// Cause trials share a directory. Each one must start from the seed alone.
// The single-file interpreter can check the seed, but has no helper package.
func TestDevEditTrials(t *testing.T) {
	t.Setenv("MARMOT_USER_PART", "1")
	dir := t.TempDir()
	modes, err := parseModes("dev-edit")
	if err != nil {
		t.Fatal(err)
	}
	rn := runner{root: "../..", work: dir, mroot: dir, marmot: filepath.Join(dir, "marmot")}
	rn.interp, rn.std, err = buildInterp(rn.root, dir)
	if err != nil {
		t.Fatal(err)
	}
	const compiler = `#!/bin/sh
set -eu
if ! grep -q 'tier1 edit' p.go; then
	test ! -e use.go && test ! -e helper/helper.go || exit 2
	echo seed >> ../calls
elif test -f use.go && test -s helper/helper.go; then
	echo helper >> ../calls
fi
cp ../ref "$3"
`
	if err := os.WriteFile(rn.marmot, []byte(compiler), 0755); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		c := rn.checkVersions(context.Background(), dir, "package main\nfunc main() {}\n", modes)
		if c.differs() || c.detail != "" || !c.ir.ran || c.ir.why != "" {
			t.Errorf("trial %d: %+v", i, c)
		}
	}
	calls, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil || string(calls) != strings.Repeat("seed\n"+strings.Repeat("helper\n", 5), 2) {
		t.Fatalf("wrong edit sequence: %q, %v", calls, err)
	}
}
