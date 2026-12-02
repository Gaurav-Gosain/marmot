package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A try that overlaps a queue memory hold carries no verdict; one before or after it does.
// A hold with no release lasts to the end of the try.
func TestHeldDuring(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pressure.log")
	old := pressureLog
	pressureLog = p
	defer func() { pressureLog = old }()
	at := func(s int64) time.Time { return time.Unix(s, 0) }
	os.WriteFile(p, []byte("1000 hold: 1900 MB available; marmot.slice held at 6000 MB\n1100 release: 4500 MB available\n2000 hold: 1500 MB available\n"), 0o644)
	for _, c := range []struct {
		name     string
		from, to int64
		held     bool
	}{
		{"before the hold", 500, 999, false},
		{"across the start", 900, 1010, true},
		{"inside", 1020, 1050, true},
		{"between holds", 1101, 1999, false},
		{"open hold", 2500, 2600, true},
	} {
		if h := heldDuring(at(c.from), at(c.to)); (h != "") != c.held {
			t.Errorf("%s: held %q", c.name, h)
		}
	}
	pressureLog = filepath.Join(t.TempDir(), "none")
	if h := heldDuring(at(0), at(5000)); h != "" {
		t.Errorf("no log: %q", h)
	}
	o := outcome{cpus: 16, modes: []string{"dev"}, tries: [][]try{{{n: 1, gw: 1, gc: 1, gr: 1, ew: 1.005, ec: 1.005, held: "the queue held the marmot jobs' memory (host memory low) 10:00:00 to 10:01:00"}}}}
	line, code := o.verdict()
	if code != exitInconclusive || !strings.Contains(line, "held the marmot jobs' memory") {
		t.Errorf("verdict %d %q", code, line)
	}
	o.tries[0][0].held = ""
	if _, code := o.verdict(); code != 0 {
		t.Errorf("without the hold: exit %d", code)
	}
}
