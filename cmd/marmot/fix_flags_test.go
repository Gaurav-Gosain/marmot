package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestFixIncompatibleFlags(t *testing.T) {
	t.Setenv("MARMOT_ROOT", "")
	old := errOut
	defer func() { errOut = old }()
	for _, arg := range []string{"-diff", "-only=fmt", "-test", "-upgrade=go1.26"} {
		var out bytes.Buffer
		errOut = &out
		flag, _, _ := strings.Cut(arg, "=")
		code := cmdFix([]string{"-json", "-code=M0001", arg})
		if code != 2 || !strings.Contains(out.String(), flag) || !strings.Contains(out.String(), "-code") || !strings.Contains(out.String(), `"exitCode":2`) {
			t.Errorf("%s: exit %d, %s", arg, code, out.String())
		}
	}
}
