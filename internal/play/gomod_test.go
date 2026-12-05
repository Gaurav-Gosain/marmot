package play

import (
	"strings"
	"testing"
)

// frontGoMod: module play, each require from its pack under root/packs, the user's own
// replaces dropped, and the host packages from the root for a program for a web page.
func TestFrontGoMod(t *testing.T) {
	user := "module example.com/x\n\ngo 1.26.0\n\nrequire (\n\tcharm.land/lipgloss/v2 v2.1.1\n\tgithub.com/rivo/uniseg v0.4.7 // indirect\n)\n\nreplace github.com/rivo/uniseg => ../uniseg\n"
	b, err := frontGoMod(true, "/root", user)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	for _, want := range []string{
		"module play\n", "go 1.26.0",
		"replace charm.land/lipgloss/v2 => /root/packs/charm.land/lipgloss/v2@v2.1.1",
		"replace github.com/rivo/uniseg => /root/packs/github.com/rivo/uniseg@v0.4.7",
		"replace github.com/Gaurav-Gosain/marmot => /root\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "../uniseg") {
		t.Errorf("the user's replace stayed:\n%s", got)
	}
	plain, err := frontGoMod(false, "", "")
	if err != nil || string(plain) != "module play\n\ngo 1.24\n" {
		t.Errorf("plain go.mod %q, %v", plain, err)
	}
}
