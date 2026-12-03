package main

import (
	"sort"
	"strings"
)

// knownKeys lists the known_failures.txt keys that cover one run of test in
// the config label on target (os/arch, empty for the host target):
//
//	NAME              every run
//	NAME@LABEL        one config (dev, release, O2, ...)
//	NAME@PLACE        every run on that target: wasm, or native for the host
//	NAME@PLACE/LABEL  one config on that target (deep_recursion@wasm/dev)
func knownKeys(test, label, target string) []string {
	place := "native"
	if target != "" {
		_, place, _ = strings.Cut(target, "/")
	}
	keys := []string{test}
	if label != "" {
		keys = append(keys, test+"@"+label)
	}
	keys = append(keys, test+"@"+place)
	if label != "" {
		keys = append(keys, test+"@"+place+"/"+label)
	}
	return keys
}

// knownRun is one run that a known_failures.txt key covered, and whether
// the run passed.
type knownRun struct {
	key  string
	pass bool
}

// coveredBy returns the runs of keys that known lists.
func coveredBy(known map[string]bool, keys []string, pass bool) []knownRun {
	var runs []knownRun
	for _, k := range keys {
		if known[k] {
			runs = append(runs, knownRun{k, pass})
		}
	}
	return runs
}

// staleKeys returns, sorted, the keys whose every covered run passed: the
// failure is gone and the line must go, or narrow to the configs that
// still fail. A key with a failing run is not stale; its passing runs get
// a note only.
func staleKeys(runs []knownRun) []string {
	failed := map[string]bool{}
	seen := map[string]bool{}
	for _, r := range runs {
		seen[r.key] = true
		if !r.pass {
			failed[r.key] = true
		}
	}
	var stale []string
	for k := range seen {
		if !failed[k] {
			stale = append(stale, k)
		}
	}
	sort.Strings(stale)
	return stale
}
