package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestKnownKeys(t *testing.T) {
	for _, c := range []struct {
		test, label, target string
		want                []string
	}{
		{"run/a", "dev", "", []string{"run/a", "run/a@dev", "run/a@native", "run/a@native/dev"}},
		{"run/a", "release", "wasip1/wasm", []string{"run/a", "run/a@release", "run/a@wasm", "run/a@wasm/release"}},
		{"run/a", "", "wasip1/wasm", []string{"run/a", "run/a@wasm"}},
	} {
		if got := knownKeys(c.test, c.label, c.target); !slices.Equal(got, c.want) {
			t.Errorf("knownKeys(%q, %q, %q) = %q, want %q", c.test, c.label, c.target, got, c.want)
		}
	}
}

func TestLoadKnownModeKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), "known_failures.txt")
	text := "# comment\nrun/sched/deep@wasm/dev  # node: stack overflow in dev\nrun/a.go\n"
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	known := loadKnown(p)
	if !known["run/sched/deep@wasm/dev"] || !known["run/a"] || len(known) != 2 {
		t.Fatalf("loadKnown = %v", known)
	}
	// The dev run on wasm is covered; the release run is checked.
	if runs := coveredBy(known, knownKeys("run/sched/deep", "dev", "wasip1/wasm"), false); len(runs) != 1 {
		t.Errorf("dev on wasm: covered by %v, want the @wasm/dev line", runs)
	}
	if runs := coveredBy(known, knownKeys("run/sched/deep", "release", "wasip1/wasm"), true); len(runs) != 0 {
		t.Errorf("release on wasm: covered by %v, want no line", runs)
	}
	if runs := coveredBy(known, knownKeys("run/sched/deep", "dev", ""), true); len(runs) != 0 {
		t.Errorf("dev on the host: covered by %v, want no line", runs)
	}
}

// A run without -modes builds in dev (or at -O): a NAME@wasm/dev line
// covers it as it covers the dev run of -modes dev.
func TestKnownLabelDefault(t *testing.T) {
	for _, c := range []struct {
		cfg  config
		want string
	}{
		{config{}, "dev"},
		{config{o: "2"}, "O2"},
		{config{o: "z"}, "Oz"},
		{config{label: "release", release: true}, "release"},
		{config{label: "gcstress"}, "gcstress"},
	} {
		if got := c.cfg.knownLabel(); got != c.want {
			t.Errorf("knownLabel(%+v) = %q, want %q", c.cfg, got, c.want)
		}
	}
	known := map[string]bool{"run/sched/deep@wasm/dev": true}
	if runs := coveredBy(known, knownKeys("run/sched/deep", config{}.knownLabel(), "wasip1/wasm"), false); len(runs) != 1 {
		t.Errorf("default config on wasm: covered by %v, want the @wasm/dev line", runs)
	}
	if runs := coveredBy(known, knownKeys("run/sched/deep", config{o: "2"}.knownLabel(), "wasip1/wasm"), false); len(runs) != 0 {
		t.Errorf("-O 2 on wasm: covered by %v, want no line", runs)
	}
}

func TestStaleKeys(t *testing.T) {
	runs := []knownRun{
		{"run/gone", true}, {"run/gone", true}, // passes everywhere: stale
		{"run/mixed@wasm", false}, {"run/mixed@wasm", true}, // fails in one config: kept
		{"run/still", false},
	}
	if got, want := staleKeys(runs), []string{"run/gone"}; !slices.Equal(got, want) {
		t.Errorf("staleKeys = %q, want %q", got, want)
	}
}
