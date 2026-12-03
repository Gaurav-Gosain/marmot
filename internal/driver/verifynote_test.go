package driver

import (
	"io"
	"os"
	"strings"
	"testing"
)

// The MARMOT_PASSCHECK note goes to stderr, which carries the JSON lines of MARMOT_OUTPUT=json.
// Only -v prints it, and only when some checker runs.
func TestVerifyNote(t *testing.T) {
	t.Setenv("MARMOT_PASSCHECK", "all")
	for _, c := range []struct {
		verbose, nocache, want bool
	}{
		{false, false, false},
		{true, false, true},
		{true, true, false},
		{false, true, false},
	} {
		cfg := Config{Verbose: c.verbose, NoCache: c.nocache, Stderr: io.Discard}
		if got := verifyNote(cfg); got != c.want {
			t.Errorf("verbose=%v nocache=%v: note=%v, want %v", c.verbose, c.nocache, got, c.want)
		}
	}
	for _, c := range []struct {
		v       string
		release bool
		want    bool
	}{
		{"0", true, false},
		{"", true, false}, // set and empty: no checker
		{"escape", false, true},
	} {
		t.Setenv("MARMOT_PASSCHECK", c.v)
		if got := verifyNote(Config{Verbose: true, Release: c.release, Stderr: io.Discard}); got != c.want {
			t.Errorf("MARMOT_PASSCHECK=%q release=%v: note=%v, want %v", c.v, c.release, got, c.want)
		}
	}
	// Unset, -release runs the default checkers; a dev build runs none.
	os.Unsetenv("MARMOT_PASSCHECK") // t.Setenv above restores it
	if !verifyNote(Config{Verbose: true, Release: true, Stderr: io.Discard}) {
		t.Error("no note for -release with the default checkers")
	}
	if verifyNote(Config{Verbose: true, Stderr: io.Discard}) {
		t.Error("a note for a dev build, which runs no checker")
	}
}

// A misspelled checker name stops the build: a -release build would otherwise run none.
func TestPasscheckUnknown(t *testing.T) {
	t.Setenv("MARMOT_PASSCHECK", "escpae")
	_, err := build1(Config{Stderr: io.Discard})
	if err == nil || !strings.Contains(err.Error(), "escpae") || !strings.Contains(err.Error(), "escape, noptr, bigval") {
		t.Fatalf("want an error that names escpae and the known values, got %v", err)
	}
}
