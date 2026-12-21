package main

import (
	"strings"
	"testing"
)

// Every default program calls the recursion shapes from main; -interp programs (no runtime
// import) have none.
func TestRecShapes(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		src := program(seed)
		if !strings.Contains(src[strings.Index(src, "func main() {"):], "println(\"rc\", rcSelf(") {
			t.Fatalf("seed %d: main does not call the recursion shapes", seed)
		}
	}
	old2, oldI := *flExt2, *flIntp
	*flExt2, *flIntp = false, true
	defer func() { *flExt2, *flIntp = old2, oldI }()
	if src := program(1); strings.Contains(src, "rcSelf") {
		t.Error("an -interp program has the recursion shapes")
	}
}
