package main

import (
	"os/exec"
	"slices"
	"testing"
)

// TestDevWarmToolchain checks the marmot-dev-warm row: a Tier1 dev build without Env, so its
// warm builds keep the cache (Build gets nocache=false) and link install-std's -O 2 objects.
func TestDevWarmToolchain(t *testing.T) {
	var tc *Toolchain
	for _, c := range toolchains() {
		if c.Name == "marmot-dev-warm" {
			tc = &c
		}
	}
	if tc == nil {
		t.Fatal("no marmot-dev-warm toolchain")
	}
	if !tc.Tier1 || len(tc.Env) != 0 {
		t.Fatalf("marmot-dev-warm: Tier1=%v Env=%q, want Tier1 and no Env", tc.Tier1, tc.Env)
	}
	argv := tc.Build("/r", "./p", "/o", false)
	if slices.Contains(argv, "-nocache") || slices.Contains(argv, "-O") || slices.Contains(argv, "-release") {
		t.Errorf("marmot-dev-warm argv %q: want a plain dev build", argv)
	}
	for _, c := range toolchains() {
		if c.Tier1 && c.Name != "marmot-dev-warm" {
			t.Errorf("%s: only marmot-dev-warm is Tier1", c.Name)
		}
	}
}

// TestTier1Env checks that tier1Env turns tier 1 on over the harness's MARMOT_TIER1=0 (os/exec
// keeps the last value of a repeated variable) and raises the cache limit.
func TestTier1Env(t *testing.T) {
	base := []string{"PATH=/usr/bin:/bin", "MARMOT_CACHE_MAX_MB=512", "MARMOT_TIER1=0"}
	env := tier1Env(base)
	if len(base) != 3 {
		t.Fatal("tier1Env changed its argument")
	}
	c := exec.Command("sh", "-c", "echo $MARMOT_TIER1 $MARMOT_CACHE_MAX_MB")
	c.Env = env
	out, err := c.Output()
	if err != nil {
		t.Skip("no sh:", err)
	}
	if got := string(out); got != "1 4096\n" {
		t.Errorf("tier1Env: the build sees %q, want \"1 4096\"", got)
	}
}

func TestTier1Status(t *testing.T) {
	for _, c := range []struct{ prep, sha, want string }{
		{"aa", "aa", "no_tier1"},
		{"aa", "bb", "ok"},
		{"", "", "ok"},
	} {
		if got := tier1Status(c.prep, c.sha); got != c.want {
			t.Errorf("tier1Status(%q, %q) = %q, want %q", c.prep, c.sha, got, c.want)
		}
	}
}
