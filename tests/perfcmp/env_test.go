package main

import (
	"slices"
	"testing"
)

func TestParseEnv(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
		bad  bool
	}{
		{"", nil, false},
		{"MARMOT_TIER0_MIR=1", []string{"MARMOT_TIER0_MIR=1"}, false},
		{"A=1  B=2", []string{"A=1", "B=2"}, false},
		{"MARMOT_BACKEND_FLAGS=-loop-align=64 -max-bytes-for-alignment=15 X_2=",
			[]string{"MARMOT_BACKEND_FLAGS=-loop-align=64 -max-bytes-for-alignment=15", "X_2="}, false},
		{"A=x -v 2B=y", nil, true},
		{"A=1 B", nil, true},
		{"F=-O2 -v", []string{"F=-O2 -v"}, false},
		{"-loop-align=64", nil, true},
		{"=1", nil, true},
	} {
		got, err := parseEnv(c.in)
		if (err != nil) != c.bad || !slices.Equal(got, c.want) {
			t.Errorf("parseEnv(%q) = %q, %v; want %q, bad %v", c.in, got, err, c.want, c.bad)
		}
	}
}

func TestEnvFlagRepeats(t *testing.T) {
	var e envFlag
	for _, s := range []string{"A=1 B=2", "MARMOT_BACKEND_FLAGS=-x=1 -y=2"} {
		if err := e.Set(s); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"A=1", "B=2", "MARMOT_BACKEND_FLAGS=-x=1 -y=2"}; !slices.Equal(e, want) {
		t.Errorf("got %q, want %q", []string(e), want)
	}
}
