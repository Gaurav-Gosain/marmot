package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// A zero identity means that there was no marmot difference. This includes
// candidates that stock Go could not build or run.
type failureID struct {
	mode, side, category string
	want, got            string
	field                int
	wantPanic, gotPanic  string
	wantCode, gotCode    int
	wantRace, gotRace    string
	wantLabel, gotLabel  string
}

type comparison struct {
	id          failureID
	why, detail string // display only
	shrinkLog   string
	reproduced  bool
	failed      mode
	ir          interpResult
}

func (c comparison) inMode(m mode, ir interpResult) comparison {
	c.failed, c.ir = m, ir
	c.id.mode = m.String()
	if m.name != "" {
		c.why = m.name + ": " + c.why
	}
	if ir.ran {
		c.id.side = "lowering"
		if ir.why != "" {
			c.id.side = "ssa or front end"
		}
		c.why = c.id.side + ": " + c.why
	}
	if ir.detail != "" {
		c.detail += "\n" + ir.detail
	}
	return c
}

func (c comparison) differs() bool {
	return c.id.category != ""
}

func (c comparison) sameFailure(other comparison) bool {
	return c.differs() && c.id == other.id
}

// Keep digits in labels such as c1 and c2, and in type names such as int32.
var number = regexp.MustCompile(`[+-]?\b(0[xX][[:xdigit:]]+|[0-9]+(\.[0-9]*)?([eE][+-]?[0-9]+)?)\b`)
var location = regexp.MustCompile(`([^\s:]+:[0-9]+(:[0-9]+)?:?|[^\s:]*[/\\][^\s:]+)`)

func diagnostic(msg string) string {
	// The first line can be a wrapper shared by unrelated backend errors.
	line, rest, _ := strings.Cut(strings.TrimSpace(msg), "\n")
	if strings.HasPrefix(line, "# ") || strings.Contains(line, "marmot-backend failed:") {
		line += " " + firstLine(rest)
	}
	return strings.TrimSpace(number.ReplaceAllString(location.ReplaceAllString(line, ""), "#"))
}

func buildFailure(b outcome, bad string) comparison {
	msg := bad
	var id failureID
	switch bad {
	case "":
		msg = b.stdout + b.stderr
		id = failureID{category: "compile error", got: diagnostic(msg)}
	case "timeout":
		id = failureID{category: "build timeout"}
	default:
		id = failureID{category: "build launch", got: diagnostic(bad)}
	}
	return comparison{id: id, why: "compile error: " + firstLine(msg)}
}

func runDifference(want, got outcome, bad string) comparison {
	c := compareRun(want, got, bad)
	if c.differs() {
		w, wr := raceReport(want.stderr)
		g, gr := raceReport(got.stderr)
		if c.id.category == "stderr" && (wr != "" || gr != "") {
			// Stack addresses, access order and goroutine numbers are
			// scheduling details, not the failing observation.
			c.id = outputDifference("stderr", normStderr(w), normStderr(g)).id
		}
		c.id.wantCode, c.id.gotCode = want.code, got.code
		c.id.wantPanic, c.id.gotPanic = crashText(want), crashText(got)
		c.id.wantRace, c.id.gotRace = wr, gr
	}
	return c
}

func compareRun(want, got outcome, bad string) comparison {
	switch {
	case bad == "timeout":
		return comparison{id: failureID{category: "run timeout"}, why: "run: " + bad}
	case bad != "":
		return comparison{id: failureID{category: "run launch", got: diagnostic(bad)}, why: "run: " + bad}
	case got.code != want.code:
		id := failureID{category: "exit"}
		return comparison{id: id, why: fmt.Sprintf("exit %d, want %d", got.code, want.code)}
	case got.stdout != want.stdout:
		return outputDifference("stdout", want.stdout, got.stdout)
	}
	w, g := normStderr(want.stderr), normStderr(got.stderr)
	if g != w {
		return outputDifference("stderr", w, g)
	}
	return comparison{}
}

// The signal can follow a generic fatal error, or stand alone in
// an abort, quit or cgo report. Never use an ordinary print as a crash.
var signalLine = regexp.MustCompile(`^(?:\[signal )?(SIG[A-Z0-9]+):|^\[signal ([0-9]+) addr=`)

func crashText(o outcome) string {
	var msg, signal string
	for line := range strings.SplitSeq(o.stderr, "\n") {
		if msg == "" && (strings.HasPrefix(line, "panic: ") || strings.HasPrefix(line, "fatal error: ") || line == "fatal: fault in signal handler") {
			msg = number.ReplaceAllString(line, "#")
		}
		if signal == "" {
			if m := signalLine.FindStringSubmatch(line); m != nil {
				signal = m[1] + m[2]
			}
		}
	}
	return strings.TrimSpace(msg + " " + signal)
}

// Keep the first user frame of each conflicting access, not the frames
// that created the goroutines. The accesses can arrive in either order.
func raceReport(stderr string) (string, string) {
	before, report, ok := strings.Cut(stderr, "WARNING: DATA RACE\n")
	if !ok {
		return stderr, ""
	}
	before = strings.TrimSuffix(before, "==================\n")
	report, _, _ = strings.Cut(report, "\n==================")
	first, second, _ := strings.Cut(report, "\nPrevious ")
	frame := func(stack string) string {
		for line := range strings.SplitSeq(stack, "\n") {
			if strings.HasPrefix(line, "Goroutine ") {
				break
			}
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "main.") {
				if i := strings.LastIndexByte(line, '('); i > 0 {
					return line[:i]
				}
			}
		}
		return ""
	}
	a, b := frame(first), frame(second)
	return before, strings.TrimSpace("race " + min(a, b) + " " + max(a, b))
}

func outputDifference(stream, want, got string) comparison {
	id := failureID{category: stream}
	n, w, g := differingLine(want, got)
	why := stream + " differs: " + describeLine(n, w, g)
	w, id.wantLabel = observation(w)
	g, id.gotLabel = observation(g)
	id.want, id.got = number.ReplaceAllString(w, "#"), number.ReplaceAllString(g, "#")
	wf, gf := strings.Fields(w), strings.Fields(g)
	for id.field < min(len(wf), len(gf)) && wf[id.field] == gf[id.field] {
		id.field++
	}
	return comparison{id: id, why: why}
}

func raceChanged(a, b string) bool { return a != "" && b != "" && a != b }

// Use all modes for confirmation, the label probe and replay.
// Smaller candidates need only the failing mode.
func reduce(src string, modes []mode, first comparison, check func(context.Context, string, []mode) comparison) (string, comparison, string) {
	repeats := [2]comparison{check(context.Background(), src, modes), check(context.Background(), src, modes)}
	var log string
	// Relax only the side whose race stacks actually varied. A missing
	// race or a different category still makes the failure intermittent.
	var want, got bool
	for _, c := range repeats {
		want = want || raceChanged(first.id.wantRace, c.id.wantRace)
		got = got || raceChanged(first.id.gotRace, c.id.gotRace)
	}
	project := func(c comparison) comparison {
		if want && c.id.wantRace != "" {
			c.id.wantRace = "race"
		}
		if got && c.id.gotRace != "" {
			c.id.gotRace = "race"
		}
		return c
	}
	if want || got {
		log = "Race functions varied across runs. The reducer matches the race without function names.\n"
		first = project(first)
	}
	for _, c := range repeats {
		if !first.sameFailure(project(c)) {
			return src, comparison{shrinkLog: log}, " (intermittent failure, skipped shrinking)"
		}
	}
	failed := []mode{first.failed}
	ctx, cancel := context.WithTimeout(context.Background(), *flTime)
	// The label probe is a candidate too. Charge it to the same
	// budget and run the type check before starting either compiler.
	labeled := labelPrints(src, first.id.category)
	target := first
	original := src
	src, note := shrink(ctx, src, labeled, *flLimit, func(s string) bool {
		if s == labeled {
			probe := project(check(ctx, s, modes))
			if !labeledMatch(first, probe) {
				return false
			}
			target = probe
			return true
		}
		return target.sameFailure(project(check(ctx, s, failed)))
	})
	cancel()
	// The deadline may have interrupted the probe.
	if src == original {
		target = first
	}
	if labeled != original {
		if target.id != first.id {
			log += "The reducer added labels to the failing output stream.\n"
		} else {
			log += "The reducer could not confirm a label for this failure. It uses the original output.\n"
		}
	}
	replay := check(context.Background(), src, modes)
	replay.shrinkLog = log
	if !target.sameFailure(project(replay)) {
		if !replay.differs() {
			if replay.detail == "" {
				replay.why = "No difference."
			} else {
				replay.why = "The comparison failed."
			}
		}
		return src, replay, note + " (replay did not reproduce the same failure)"
	}
	replay.reproduced = true
	return src, replay, note
}
