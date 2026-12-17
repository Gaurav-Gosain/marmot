package main

import (
	_ "embed"
	"strings"
)

// cards_allow.txt: the functions that may copy with runtime.memmove or slicecopy (calls that
// mark no card) into memory that may be the heap. Each line is
//
//	FUNC [needs CALLEE] # why its copies need no card
//
// A function with "needs CALLEE" copies pointers through CALLEE (rt_wbmove), and the
// checker rejects it when no call to CALLEE is reachable.
//
//go:embed cards_allow.txt
var cardsAllowText string

type cardsAllowEntry struct {
	needs string // a callee that must be reachable, or ""
	why   string
}

var cardsAllow = parseCardsAllow(cardsAllowText)

func parseCardsAllow(s string) map[string]cardsAllowEntry {
	out := map[string]cardsAllowEntry{}
	for l := range strings.SplitSeq(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		code, why, _ := strings.Cut(l, "#")
		fs := strings.Fields(code)
		if len(fs) == 0 {
			continue
		}
		e := cardsAllowEntry{why: strings.TrimSpace(why)}
		if len(fs) == 3 && fs[1] == "needs" {
			e.needs = fs[2]
		}
		out[strings.TrimPrefix(fs[0], "@")] = e // Func.Name has no @
	}
	return out
}
