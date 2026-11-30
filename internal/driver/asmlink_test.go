package driver

import (
	"errors"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/loader"
)

// A link that fails on an assembly-only function names the .s file and the
// function first, and says the tags do not help; other link errors stay
// as they are.
func TestAsmLinkError(t *testing.T) {
	fs := []loader.AsmFunc{{Pkg: "github.com/junegunn/fzf/src/algo", Name: "IndexByteTwo", File: "/mod/fzf/src/algo/indexbyte2_arm64.s"}}
	link := errors.New("clang failed: exit status 1\nld: undefined symbol: github.com/junegunn/fzf/src/algo.IndexByteTwo")
	got := asmLinkError(link, fs).Error()
	for _, want := range []string{"indexbyte2_arm64.s: github.com/junegunn/fzf/src/algo.IndexByteTwo is written in Go assembly", "purego and noasm tags", "undefined symbol"} {
		if !strings.Contains(got, want) {
			t.Errorf("error does not say %q:\n%s", want, got)
		}
	}
	if !strings.HasPrefix(got, "indexbyte2_arm64.s:") {
		t.Errorf("the note does not come first:\n%s", got)
	}
	other := errors.New("ld: undefined symbol: main.missing")
	if asmLinkError(other, fs) != other {
		t.Errorf("an unrelated link error changed")
	}
}
