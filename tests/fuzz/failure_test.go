package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func stdoutDiff(w, g string) comparison {
	return runDifference(outcome{stdout: w}, outcome{stdout: g}, "")
}

func stderrDiff(w, g string) comparison {
	return runDifference(outcome{stderr: w}, outcome{stderr: g}, "")
}

func compileError(msg string) comparison {
	return buildFailure(outcome{code: 1, stderr: msg}, "")
}

const pairSource = "package main\nfunc main() {\n\tprintln(1)\n\tprintln(2)\n}\n"

// Deleting println(2) exposes a different failure. Deleting println(1)
// makes the program pass. Deleting the brace breaks the reference.
func TestRejectChangedFailure(t *testing.T) {
	out := stdoutDiff("edge 1\n", "edge 2\n")
	build := compileError("marmot-backend failed: exit status 1\nLLVM ERROR: bad operand 5")
	timeout := runDifference(outcome{}, outcome{}, "timeout")
	dev, release := mode{name: "dev"}, mode{name: "release"}
	lowering := interpResult{ran: true}
	left := stderrDiff("sd 3\npanic: a 1\ntrace", "sd 8\nfatal error: b 2\ntrace")
	crash := func(msg string) outcome { return outcome{code: 2, stderr: msg} }
	nilPtr := crash("sd 7\npanic: runtime error: nil pointer dereference\nstack")
	index := crash("sd 7\npanic: runtime error: index out of range [3]\nstack")
	killed := func(sig string) outcome {
		o, bad := sh(5*time.Second, t.TempDir(), nil, "/bin/sh", "-c", "kill -"+sig+" $$")
		if bad != "" || o.code >= 0 {
			t.Fatalf("expected signal %s, got %+v, %q", sig, o, bad)
		}
		return o
	}
	term, kill := killed("TERM"), killed("KILL")
	signalOutput := func(o outcome) comparison {
		got := o
		got.stdout = "edge 2"
		return runDifference(o, got, "")
	}
	printed := outcome{code: 2, stdout: "edge 1", stderr: "panic: x"}
	for _, tc := range []struct {
		name         string
		first, other comparison
	}{
		{"stdout to compile", out, build},
		{"stdout label", out, stdoutDiff("loopvars 1\n", "loopvars 2\n")},
		{"stdout field", stdoutDiff("gen 2 3", "gen 4 3"), stdoutDiff("gen 2 3", "gen 2 4")},
		{"unlabeled", stdoutDiff("1", "2"), stdoutDiff("1 3", "2 3")},
		{"stderr label", stderrDiff("c1 4", "c1 3"), stderrDiff("c2 4", "c2 3")},
		{"want panic", left, stderrDiff("sd 3\npanic: c 1", "sd 8\nfatal error: b 2")},
		{"got fatal", left, stderrDiff("sd 3\npanic: a 1", "sd 8\nfatal error: c 2")},
		{"diagnostic", build, compileError("marmot-backend failed: exit status 1\nLLVM ERROR: unknown type 2")},
		{"build timeout", build, buildFailure(outcome{}, "timeout")},
		{"run timeout", timeout, buildFailure(outcome{}, "timeout")},
		{"launch", timeout, runDifference(outcome{}, outcome{}, "permission denied")},
		{"exit got", runDifference(outcome{}, outcome{code: 1}, ""), runDifference(outcome{}, outcome{code: 2}, "")},
		{"exit want", runDifference(outcome{code: 1}, outcome{}, ""), runDifference(outcome{code: 2}, outcome{}, "")},
		{"exit panic", runDifference(outcome{}, nilPtr, ""), runDifference(outcome{}, index, "")},
		{"reference panic", runDifference(nilPtr, outcome{}, ""), runDifference(index, outcome{}, "")},
		{"stdout panic", runDifference(printed, nilPtr, ""), runDifference(printed, index, "")},
		{"timeout panic", runDifference(outcome{}, nilPtr, "timeout"), runDifference(outcome{}, index, "timeout")},
		{"signal", runDifference(outcome{}, term, ""), runDifference(outcome{}, kill, "")},
		{"stdout signal", signalOutput(term), signalOutput(kill)},
		{"abort", runDifference(outcome{}, crash("42\nSIGSEGV: segmentation violation"), ""), runDifference(outcome{}, crash("42\nSIGABRT: abort"), "")},
		{"mode", out.inMode(dev, lowering), out.inMode(release, lowering)},
		{"same side", out.inMode(dev, lowering), build.inMode(dev, lowering)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checks := 0
			check := func(s string) comparison {
				checks++
				switch {
				case !strings.HasSuffix(s, "}\n"):
					return comparison{detail: "stock Go build failed"}
				case !strings.Contains(s, "println(1)"):
					return comparison{}
				default:
					return tc.other
				}
			}
			got, _ := shrink(t.Context(), pairSource, "", 100, func(s string) bool { return tc.first.sameFailure(check(s)) })
			t.Logf("%d candidate checks", checks)
			if got != pairSource {
				t.Errorf("accepted a change from %+v to %+v:\n%s", tc.first.id, tc.other.id, got)
			}
		})
	}
}

// Dropping a line changes the line number and the values. The replay
// changes the label even though the source has not changed again.
func TestReductionReplay(t *testing.T) {
	modes, _ := parseModes("dev,release")
	first := stdoutDiff("before\nedge 35\n", "before\nedge -9\n")
	first = first.inMode(modes[1], interpResult{})
	same := stdoutDiff("edge -8\n", "edge 6\n").inMode(modes[1], interpResult{})
	other := stdoutDiff("keys 1\n", "keys 2\n").inMode(modes[1], interpResult{})
	checks, repeats, replays := 0, 0, 0
	check := func(_ context.Context, s string, ms []mode) comparison {
		if len(ms) == 2 {
			if s == pairSource {
				repeats++
				return first
			}
			replays++
			return other
		}
		checks++
		if len(ms) != 1 || ms[0].name != "release" {
			t.Fatalf("unexpected modes %v", ms)
		}
		if !strings.HasSuffix(s, "}\n") {
			return comparison{detail: "stock Go build failed"}
		}
		if !strings.Contains(s, "println(1)") {
			return comparison{}
		}
		return same
	}
	got, replay, note := reduce(pairSource, modes, first, check)
	t.Logf("%d candidate checks, %d repeats, %d replays", checks, repeats, replays)
	if got != strings.Replace(pairSource, "\tprintln(2)\n", "", 1) || repeats != 2 || replays != 1 ||
		replay.id != other.id || !strings.Contains(note, "replay") {
		t.Errorf("unexpected reduction %q, replay %+v, note %q", got, replay, note)
	}
}

func TestIntermittentFailure(t *testing.T) {
	first := runDifference(outcome{}, outcome{}, "timeout")
	calls := 1
	check := func(_ context.Context, src string, _ []mode) comparison {
		calls++
		if src != pairSource {
			t.Error("tried to shrink an intermittent failure")
		}
		if calls == 2 {
			return compileError("bad operand")
		}
		return first
	}
	got, _, note := reduce(pairSource, []mode{{}}, first, check)
	if got != pairSource || calls != 3 || !strings.Contains(note, "intermittent") {
		t.Errorf("got %q after %d checks, note %q", got, calls, note)
	}
}
