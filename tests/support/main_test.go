package main

import "testing"

// TestPublicNote: the support matrix prints a known failure note without the owner, the commit
// hashes and "pre-existing".
func TestPublicNote(t *testing.T) {
	for in, want := range map[string]string{
		"wrong output under gcstress on main fe66a5c7 (pre-existing, seen 2026-12-05)":            "wrong output under gcstress (seen 2026-12-05)",
		"wrong output under stress on main 0aec089d and d043a6d1 (pre-existing, seen 2026-12-14)": "wrong output under stress (seen 2026-12-14)",
		"fails on main 0aec089d, d043a6d1 and 1234abcd at -Oz":                                    "fails at -Oz",
		"times out: its 200 rounds take over 20 s (pre-existing)":                                 "times out: its 200 rounds take over 20 s",
		"wasip1: no pc table on wasm (Callers, Caller); wasm owns the fix":                        "wasip1: no pc table on wasm (Callers, Caller)",
		"release merges the panic calls. backend owns the fix":                                    "release merges the panic calls",
		"  map index evaluation order differs from gc  ":                                          "map index evaluation order differs from gc",
		"the stage of main in a sentence stays":                                                   "the stage of main in a sentence stays",
	} {
		if got := publicNote(in); got != want {
			t.Errorf("publicNote(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}
