package driver

import (
	"testing"
	"time"
)

// marmot-backend runs get no deadline unless MARMOT_TOOL_TIMEOUT is set:
// the backend limits each job itself (Watchdog.cpp), and a flat 10 minutes
// for the whole batch killed slow but healthy builds. Other tools keep it.
func TestToolTimeoutBackend(t *testing.T) {
	t.Setenv("MARMOT_TOOL_TIMEOUT", "")
	if d := toolTimeoutFor("/x/build/bin/marmot-backend"); d != 0 {
		t.Errorf("marmot-backend deadline %v, want none", d)
	}
	if d := toolTimeoutFor("/usr/bin/ld"); d != 10*time.Minute {
		t.Errorf("ld deadline %v, want 10m", d)
	}
	ctx, cancel := toolContext("/x/build/bin/marmot-backend")
	defer cancel()
	if _, ok := ctx.Deadline(); ok {
		t.Errorf("marmot-backend context has a deadline")
	}
	t.Setenv("MARMOT_TOOL_TIMEOUT", "90s")
	if d := toolTimeoutFor("/x/build/bin/marmot-backend"); d != 90*time.Second {
		t.Errorf("marmot-backend deadline with MARMOT_TOOL_TIMEOUT=90s: %v", d)
	}
}
