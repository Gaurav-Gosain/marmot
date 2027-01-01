package main

import "testing"

// A build takes the flags that it shares with the go command from GOFLAGS. A flag on the command
// line wins, and an entry that marmot does not know changes nothing.
func TestBuildGOFLAGS(t *testing.T) {
	for _, tc := range []struct {
		env           string
		args          []string
		vcs, mod, tag string
		trim          bool
	}{
		{env: `'-tags=a b' "-trimpath" '-ldflags=-s -buildvcs=false'`, tag: "a,b", trim: true, vcs: "auto"},
		{env: "", vcs: "auto"},
		{env: "-buildvcs=false -trimpath", vcs: "false", trim: true},
		{env: "-buildvcs --mod=vendor -tags=a,b -p=4", vcs: "true", mod: "vendor", tag: "a,b"},
		{env: "-buildvcs=false -tags=a -trimpath", args: []string{"-buildvcs=true", "-tags=c", "-trimpath=false"}, vcs: "true", tag: "c"},
	} {
		t.Setenv("GOFLAGS", tc.env)
		fs, b := newBuildFlags("build")
		if err := fs.Parse(tc.args); err != nil {
			t.Fatal(err)
		}
		if err := applyGOFLAGS(fs); err != nil {
			t.Fatal(err)
		}
		if *b.buildvcs != tc.vcs || *b.mod != tc.mod || *b.tags != tc.tag || *b.trimpath != tc.trim {
			t.Errorf("GOFLAGS=%q %v: buildvcs %q mod %q tags %q trimpath %v", tc.env, tc.args, *b.buildvcs, *b.mod, *b.tags, *b.trimpath)
		}
	}
}
