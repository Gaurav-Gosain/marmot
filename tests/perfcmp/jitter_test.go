package main

import (
	"testing"
	"time"
)

func TestLayoutPads(t *testing.T) {
	a, b := layoutPads(4, 7), layoutPads(4, 7)
	if len(a) != 4 || a[0] != 0 {
		t.Fatalf("pads %v: want 4 with 0 first", a)
	}
	seen := map[int]bool{}
	for i, p := range a {
		if p != b[i] {
			t.Errorf("seed 7 gave %v and %v", a, b)
		}
		if p%16 != 0 || p < 0 || p > 4096 || seen[p] {
			t.Errorf("pad %d in %v: want distinct multiples of 16 up to 4096", p, a)
		}
		seen[p] = true
	}
	if c := layoutPads(4, 8); c[1] == a[1] && c[2] == a[2] && c[3] == a[3] {
		t.Errorf("seeds 7 and 8 gave the same pads %v", a)
	}
	ps := jitterProgs([]program{{name: "iface", args: []string{"x"}}}, a)
	if len(ps) != 4 || ps[0].name != "iface@0" || ps[1].base != "iface" || ps[1].pad != a[1] {
		t.Errorf("jitterProgs: %+v", ps)
	}
	if jitterRuns(7, 4) != 4 || jitterRuns(20, 4) != 5 {
		t.Errorf("jitterRuns(7, 4) = %d, jitterRuns(20, 4) = %d; want 4 and 5", jitterRuns(7, 4), jitterRuns(20, 4))
	}
}

// iface's shape: the same code, slow at one layout of B only, and A slow at
// another pad, so A's own spread covers the pad-0 ratio: PLACEMENT. A real
// regression is slower at every pad: WORSE.
func TestLayoutLine(t *testing.T) {
	ms := func(v float64) time.Duration { return time.Duration(v * float64(time.Millisecond)) }
	res := func(pairs ...[2]float64) []padResult {
		var rs []padResult
		for i, p := range pairs {
			rs = append(rs, padResult{prog: "p", pad: 16 * i, a: ms(p[0]), b: ms(p[1]), rw: p[1] / p[0]})
		}
		return rs
	}
	if l := layoutLine(res([2]float64{414, 603}, [2]float64{610, 414}, [2]float64{414, 416}, [2]float64{415, 413})); l.mark != "PLACEMENT" {
		t.Errorf("placement case: %+v, want PLACEMENT", l)
	}
	if l := layoutLine(res([2]float64{400, 420}, [2]float64{410, 431}, [2]float64{405, 425}, [2]float64{402, 422})); l.mark != "WORSE" {
		t.Errorf("regression case: %+v, want WORSE", l)
	}
	if l := layoutLine(res([2]float64{400, 412}, [2]float64{401, 400}, [2]float64{400, 401}, [2]float64{402, 401})); l.mark == "PLACEMENT" {
		t.Errorf("A has no spread to cover a 3%% pad-0 ratio: %+v, want no PLACEMENT", l)
	}
}
