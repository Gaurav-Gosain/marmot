package driver

import (
	"strings"
	"testing"
)

func TestToolMessage(t *testing.T) {
	var b strings.Builder
	for i := range 200 {
		b.WriteString("ld: warning: object file (/tmp/x/m" + string(rune('a'+i%26)) + ".o) was built for newer macOS version (27.2.1) than being linked (27.2)\n")
	}
	b.WriteString("Undefined symbols for architecture arm64:\n  \"_grpc_x\", referenced from:\nld: symbol(s) not found for architecture arm64\n")
	m := toolMessage(b.String())
	if !strings.Contains(m, "Undefined symbols") || !strings.Contains(m, "symbol(s) not found") {
		t.Errorf("the link error is lost:\n%s", m)
	}
	if strings.Contains(m, "was built for newer") || !strings.Contains(m, "(200 linker warnings") {
		t.Errorf("the version warnings are not summed up:\n%s", m)
	}
	// A long output keeps its start and its end.
	var c strings.Builder
	c.WriteString("first line\n")
	for range 500 {
		c.WriteString("middle middle middle middle\n")
	}
	c.WriteString("error: the real one\n")
	m = toolMessage(c.String())
	if !strings.HasPrefix(m, "first line") || !strings.HasSuffix(m, "error: the real one") || !strings.Contains(m, "bytes left out") || len(m) > 4100 {
		t.Errorf("head and tail not kept (%d bytes):\n%.200s ... %.200s", len(m), m, m[max(0, len(m)-200):])
	}
	if s := toolMessage("short\n"); s != "short" {
		t.Errorf("short output: %q", s)
	}
}
