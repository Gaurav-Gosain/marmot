package driver

import (
	"io"
	"testing"
)

// The MARMOT_PASSCHECK note goes to stderr, which carries the JSON lines of MARMOT_OUTPUT=json.
// Only -v prints it.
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
	t.Setenv("MARMOT_PASSCHECK", "0")
	if verifyNote(Config{Verbose: true, Stderr: io.Discard}) {
		t.Error("note with MARMOT_PASSCHECK=0")
	}
}
