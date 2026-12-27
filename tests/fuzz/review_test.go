package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func runtimeExit(msg string) comparison {
	return runDifference(outcome{}, outcome{code: 2, stderr: msg}, "")
}

func TestHandledSignals(t *testing.T) {
	for _, tc := range []struct{ reason, a, b string }{
		{"unexpected signal during runtime execution", "SIGILL", "SIGFPE"},
		{"fault", "SIGBUS", "SIGSEGV"},
	} {
		t.Run(tc.a, func(t *testing.T) {
			report := func(name, addr string) comparison {
				return runtimeExit(fmt.Sprintf("fatal error: %s\n[signal %s: fault code=0x1 addr=%s pc=%s]\n", tc.reason, name, addr, addr))
			}
			first := report(tc.a, "0x314")
			if first.sameFailure(report(tc.b, "0x314")) || !first.sameFailure(report(tc.a, "0x891")) {
				t.Errorf("lost the signal name or retained its address: %+v", first.id)
			}
		})
	}
}

func TestPrintBeforeAbort(t *testing.T) {
	const dd = "dd 1 2 3 4 5 6 7 8 9 10 11 12 13\n"
	const sd = "sd 863 767\n"
	const abort = "SIGABRT: abort\n"
	a := runtimeExit(dd + sd + abort)
	if !a.sameFailure(runtimeExit(sd+abort)) || a.sameFailure(runtimeExit(dd+sd+"SIGQUIT: quit\nPC=0x1\n")) {
		t.Errorf("ordinary output masked the crash: %+v", a.id)
	}
	if !runtimeExit(dd).sameFailure(runtimeExit(sd)) {
		t.Error("ordinary prints identified an exit without a crash report")
	}
}

func raceExit(a, b string) comparison {
	report := fmt.Sprintf(`==================
WARNING: DATA RACE
Read at 0x123 by goroutine 7:
  runtime.mapaccess()
      runtime.go:12 +0x44
  main.%s()
      p.go:38 +0x61
  main.caller()
      p.go:77 +0x78

Previous write at 0x123 by goroutine 8:
  main.%s()
      p.go:83 +0x71

Goroutine 7 (running) created at:
  main.main()
      p.go:99 +0x01
==================
`, a, b)
	return runDifference(outcome{}, outcome{code: 66, stderr: report}, "")
}

func TestRaceStacks(t *testing.T) {
	if raceExit("first", "first").sameFailure(raceExit("second", "second")) {
		t.Error("accepted a different pair of racing functions")
	}
	first := raceExit("first", "second")
	if !first.sameFailure(raceExit("second", "first")) || first.sameFailure(raceExit("first", "third")) {
		t.Errorf("expected both accesses in either order: %+v", first.id)
	}
}

func TestRaceSchedule(t *testing.T) {
	modes, _ := parseModes("dev,race")
	race := func(name string) comparison { return raceExit(name, name).inMode(modes[1], interpResult{}) }
	first := race("first")
	calls := 0
	got, replay, note := reduce(pairSource, modes, first, func(_ context.Context, s string, ms []mode) comparison {
		calls++
		if !strings.HasSuffix(s, "}\n") || !strings.Contains(s, "println(1)") {
			return comparison{}
		}
		if calls == 2 {
			return first
		}
		return race("second")
	})
	log := string(failLog(1, "", first, replay))
	if got == pairSource || note != "" || !strings.Contains(log, "race without function names") {
		t.Errorf("did not keep and log a varying race: %q, %q, %q", got, note, log)
	}
}

// Simulate the seed 4251 observations. Only one deletion exposes the
// other wrong value. The comparison includes any marker in the print.
func TestUnlabeledObservations(t *testing.T) {
	prefix := func(s, expr string) (string, bool) {
		m := regexp.MustCompile(`println\((?:"([^"]+)", )?` + regexp.QuoteMeta(expr) + `\)`).FindStringSubmatch(s)
		if m == nil {
			return "", false
		}
		if m[1] == "" {
			return "", true
		}
		return m[1] + " ", true
	}
	for _, key := range []bool{false, true} {
		t.Run(map[bool]string{false: "variable", true: "map key"}[key], func(t *testing.T) {
			src := "package main\nvar v0, v2 int\nfunc main() {\n\tprintln(v0)\n\tprintln(v2)\n}\n"
			if key {
				src = "package main\nvar m map[int]int\nfunc main() {\n\tprintln(\"dd\")\n\tfor k := 0; k < 8; k++ {\n\t\tprintln(k, m[k])\n\t}\n}\n"
			}
			modes, _ := parseModes("dev,release")
			check := func(_ context.Context, s string, ms []mode) comparison {
				if !strings.HasSuffix(s, "}\n") {
					return comparison{}
				}
				var want, got string
				if key {
					label, ok := prefix(s, "k, m[k]")
					if !ok {
						return comparison{}
					}
					k := "1"
					if !strings.Contains(s, `"dd"`) {
						k = "2"
					}
					want, got = label+k+" 0", label+k+" 123"
				} else {
					b, ok := prefix(s, "v2")
					if !ok {
						return comparison{}
					}
					if a, ok := prefix(s, "v0"); ok {
						want, got = a+"11100\n", a+"11099\n"
					}
					want += b + "58"
					got += b + "59"
				}
				return stderrDiff(want, got).inMode(modes[1], interpResult{})
			}
			first := check(t.Context(), src, modes)
			got, replay, note := reduce(src, modes, first, check)
			_, v0 := prefix(got, "v0")
			if note != "" || !replay.differs() || !strings.Contains(got, "__fuzz") || (key && !strings.Contains(got, `"dd"`)) || (!key && !v0) {
				t.Errorf("changed the failing observation: %q\n%s", note, got)
			}
		})
	}
}

func TestLabelFallback(t *testing.T) {
	modes, _ := parseModes("dev,release")
	first := stderrDiff("11100", "11099").inMode(modes[1], interpResult{})
	got, replay, note := reduce(pairSource, modes, first, func(_ context.Context, s string, ms []mode) comparison {
		if strings.Contains(s, "__fuzz") {
			return first.inMode(modes[0], interpResult{})
		}
		if !strings.Contains(s, "println(1)") || !strings.HasSuffix(s, "}\n") {
			return comparison{}
		}
		return first
	})
	if got != pairSource || replay.reproduced || !strings.Contains(note, "ambiguous") ||
		!strings.Contains(string(failLog(1, "", first, replay)), "kept the original program") {
		t.Errorf("expected the original after an ambiguous probe: %q, %q", got, note)
	}
}

func TestProbeStreams(t *testing.T) {
	const src = `package main
import "fmt"
func main() {
	n, _ := fmt.Println(0)
	fmt.Println(10+2/n)
}`
	copy, ambiguous := labelPrints(src, "stdout")
	if !ambiguous || !strings.Contains(copy, "n, _ := fmt.Println(0)") || !marker.MatchString(copy) {
		t.Errorf("unexpected labels: %s", copy)
	}
	first := stdoutDiff("10\n20\n", "11\n20\n")
	for _, tc := range []struct{ w, g, we, ge string }{
		{"10\n20\n", "10\n21\n", "", ""},
		{"10\n22\n", "11\n20\n", "", ""},
		{"10\n20\n", "11\n20\n", "extra", ""},
		{"10\n20\n", "11\n20\n", "", "extra"},
	} {
		probe := runDifference(outcome{stdout: "__fuzz1__ " + tc.w, stderr: tc.we}, outcome{stdout: "__fuzz1__ " + tc.g, stderr: tc.ge}, "")
		if labeledMatch(first, probe) {
			t.Errorf("accepted changed output %+v", tc)
		}
	}
}

func TestClosureAccess(t *testing.T) {
	race := func(src, name string, line int) comparison {
		frame := fmt.Sprintf("  main.main.%s()\n      /work/p.go:%d +0x12\n", name, line)
		report := "==================\nWARNING: DATA RACE\nWrite at 0x1 by goroutine 7:\n" + frame + "\nPrevious write at 0x1 by goroutine 8:\n" + frame + "==================\n"
		return runDifferenceAt(outcome{}, outcome{code: 66, stderr: report}, "", src)
	}
	const a, b = "run(func(){a++})\n", "run(func(){b++})\n"
	if race(a+b, "func1", 1).sameFailure(race(b, "func1", 1)) || !race(a+b, "func2", 2).sameFailure(race(b, "func1", 1)) {
		t.Error("the race must follow the source line when closures move")
	}
}

func TestRaceSurroundings(t *testing.T) {
	const header = "==================\nWARNING: DATA RACE\n"
	const one = header + "Read at 0x1:\n  main.a()\n"
	const end = "==================\n"
	for _, prefix := range []string{"WARNING: DATA RACE\n", header, one + end, one + "Previous write at 0x1:\n  main.b()\n" + end} {
		a := stderrDiff(prefix+"first\n", prefix+"different\n")
		if a.sameFailure(stderrDiff(prefix+"second\n", prefix+"different\n")) {
			t.Errorf("lost output after %q", prefix)
		}
	}
	report := one + "Previous write at 0x1:\n  main.b()\n" + end
	if runtimeExit("before\n" + report + "after\n").sameFailure(runtimeExit("before\n" + report + "changed\n")) {
		t.Error("lost ordinary output on exit")
	}
}

// Deferred output follows the ordinary print even though its call appears
// first in the source. Both observations have the same normalized text.
func TestRepeatedPrintSites(t *testing.T) {
	const src = `package main
func main() {
	defer println("gen", 21, 4)
	println("gen", 11, 2)
}
`
	modes, _ := parseModes("dev,release")
	call := regexp.MustCompile(`println\((?:"(__fuzz[0-9]+__)", )?"gen", (11|21), (2|4)\)`)
	check := func(_ context.Context, s string, _ []mode) comparison {
		var want, got string
		for _, match := range call.FindAllStringSubmatch(s, -1) {
			prefix := "gen "
			if match[1] != "" {
				prefix = match[1] + " " + prefix
			}
			want = prefix + match[2] + " " + match[3] + "\n" + want
			got = prefix + "12 " + match[3] + "\n" + got
		}
		return stderrDiff(want, got).inMode(modes[1], interpResult{})
	}
	first := check(t.Context(), src, modes)
	got, replay, note := reduce(src, modes, first, check)
	if !replay.reproduced || !strings.Contains(got, `"gen", 11, 2`) || strings.Contains(got, "defer") || !replay.id.marked() {
		t.Fatalf("reduced the wrong print: %q\n%s", note, got)
	}
}

func TestAmbiguousUsedPrints(t *testing.T) {
	const src = `package main
import "fmt"
func main() {
	_, _ = fmt.Println("gen", 11)
	_, _ = fmt.Println("gen", 21)
}
`
	modes, _ := parseModes("dev")
	first := stdoutDiff("gen 11", "gen 12").inMode(modes[0], interpResult{})
	got, replay, note := reduce(src, modes, first, func(_ context.Context, s string, _ []mode) comparison {
		if s != src {
			t.Fatalf("tried to reduce an unidentified print: %s", s)
		}
		return first
	})
	if got != src || replay.reproduced || !strings.Contains(note, "ambiguous") {
		t.Fatalf("expected a warning and the original, got %q, %s", note, got)
	}
}
