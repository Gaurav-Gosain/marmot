package ssacheck

import (
	"strings"
	"testing"
)

func TestSelect(t *testing.T) {
	for _, c := range []struct {
		v            string
		set, release bool
		escape, any  bool
	}{
		{"", false, true, true, true},    // -release default
		{"", false, false, false, false}, // other builds: none
		{"0", true, true, false, false},  // turned off
		{"all", true, false, true, true},
		{"noptr", true, true, false, true},
	} {
		s := Select(c.v, c.set, c.release)
		if s.On("escape") != c.escape || s.Any() != c.any {
			t.Errorf("%+v: escape=%v any=%v", c, s.On("escape"), s.Any())
		}
	}
	if s := Select("", false, true); !s.On("noptr") || !s.On("bigval") {
		t.Fatal("the -release default must run escape, noptr and bigval")
	}
}

func TestUnknown(t *testing.T) {
	if u := Unknown("escape, escpe,0"); len(u) != 1 || u[0] != "escpe" {
		t.Fatalf("got %v", u)
	}
}

func TestRejectText(t *testing.T) {
	r := Reject("escape", "a stack decision: main.f: t0 on the stack, but t0 is returned.")
	for _, w := range []string{"internal error", "escape checker rejects a stack decision", "main.f", "Report it", "MARMOT_PASSCHECK=0", "can then be wrong"} {
		if !strings.Contains(r, w) {
			t.Errorf("reject text misses %q: %s", w, r)
		}
	}
	// verify/check/ssacheck.sh finds rejects by these words.
	if !strings.Contains(r, "checker rejects") || strings.Contains(r, "..") || strings.Count(r, "decision") != 1 {
		t.Errorf("reject text: %s", r)
	}
}
