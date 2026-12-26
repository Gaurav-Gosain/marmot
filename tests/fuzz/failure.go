package main

import (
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
}

type comparison struct {
	id          failureID
	why, detail string // display only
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
		c.id.wantCode, c.id.gotCode = want.code, got.code
		c.id.wantPanic = crashText(want)
		c.id.gotPanic = crashText(got)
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

// A panic can follow ordinary println output. Prefer it over an earlier
// line, even when exit status or stdout is the first difference reported.
// Some runtimes print an abort message without a Go panic.
func crashText(o outcome) string {
	var fallback string
	for line := range strings.SplitSeq(o.stderr, "\n") {
		if strings.HasPrefix(line, "panic: ") || strings.HasPrefix(line, "fatal error: ") {
			return number.ReplaceAllString(line, "#")
		}
		if o.code != 0 && fallback == "" {
			text := number.ReplaceAllString(strings.TrimSpace(line), "#")
			if strings.Trim(text, "# \t") != "" {
				fallback = text
			}
		}
	}
	return fallback
}

// fmt.Println writes labels like "loopvars" to stdout. The built-in
// println writes labels like "sd" to stderr. Some prints (fmt.Printf,
// println(v0)) have no label. Keep the nonnumeric text of both lines and
// the first differing field. Identical unlabeled shapes can still collide.
func outputDifference(stream, want, got string) comparison {
	id := failureID{category: stream}
	n, w, g := differingLine(want, got)
	id.want, id.got = number.ReplaceAllString(w, "#"), number.ReplaceAllString(g, "#")
	wf, gf := strings.Fields(w), strings.Fields(g)
	for id.field < min(len(wf), len(gf)) && wf[id.field] == gf[id.field] {
		id.field++
	}
	return comparison{id: id, why: stream + " differs: " + describeLine(n, w, g)}
}

// reduce repeats the original comparison in all requested modes. Only
// candidates use the failing mode alone. Replay with the original settings.
func reduce(src string, modes []mode, first comparison, check func(string, []mode) comparison) (string, comparison, string) {
	stable := true
	for range 2 {
		if !first.sameFailure(check(src, modes)) {
			stable = false
		}
	}
	if !stable {
		return src, comparison{}, " (intermittent failure, skipped shrinking)"
	}
	failed := []mode{first.failed}
	src = shrinkWith(src, func(s string) bool {
		return first.sameFailure(check(s, failed))
	})
	replay := check(src, modes)
	if !first.sameFailure(replay) {
		if !replay.differs() {
			if replay.detail == "" {
				replay.why = "No difference."
			} else {
				replay.why = "The comparison failed."
			}
		}
		return src, replay, " (replay did not reproduce the same failure)"
	}
	return src, replay, ""
}
