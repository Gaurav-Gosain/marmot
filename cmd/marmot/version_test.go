package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
)

func TestVersionPlain(t *testing.T) {
	for _, c := range []struct {
		name  string
		tty   bool
		width int
		term  string
	}{
		{"not a terminal", false, 100, "xterm-256color"},
		{"dumb terminal", true, 100, "dumb"},
		{"narrow terminal", true, artWidth - 1, "xterm-256color"},
	} {
		var b bytes.Buffer
		printVersion(&b, diag.ModeHuman, c.tty, true, c.width, c.term)
		if got := b.String(); got != versionLine()+"\n" {
			t.Errorf("%s: got %q, want the version line alone", c.name, got)
		}
	}
}

func TestVersionArt(t *testing.T) {
	setStamp(t, "0123456789abcdef0123+dirty", "2026-12-05")
	var b bytes.Buffer
	printVersion(&b, diag.ModeHuman, true, false, 80, "xterm-256color")
	out := b.String()
	if strings.Contains(out, "\x1b[") {
		t.Errorf("NO_COLOR output has escape codes:\n%s", out)
	}
	if !strings.Contains(out, version) || !strings.Contains(out, "▀") {
		t.Errorf("art or version missing:\n%s", out)
	}
	for _, ln := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if n := len([]rune(ln)); n > artWidth {
			t.Errorf("line of %d columns is wider than %d: %q", n, artWidth, ln)
		}
	}
	if lines := strings.Count(out, "\n"); lines != (len(marlo)+1)/2 {
		t.Errorf("%d lines, want %d", lines, (len(marlo)+1)/2)
	}

	b.Reset()
	printVersion(&b, diag.ModeHuman, true, true, 80, "xterm-256color")
	if !strings.Contains(b.String(), "\x1b[0;39m") {
		t.Errorf("colour output does not use the terminal's foreground for the body")
	}
}

func TestVersionModes(t *testing.T) {
	setStamp(t, "0123456789abcdef0123", "2026-12-05")
	var b bytes.Buffer
	printVersion(&b, diag.ModePlain, true, true, 100, "xterm-256color")
	if b.String() != versionLine()+"\n" {
		t.Errorf("plain mode on a terminal: got %q, want the version line alone", b.String())
	}
	b.Reset()
	printVersion(&b, diag.ModeJSON, true, true, 100, "xterm-256color")
	want := `{"schema":1,"kind":"version","version":"` + version + `","commit":"0123456789ab","date":"2026-12-05"}` + "\n"
	if b.String() != want {
		t.Errorf("json mode: got %q, want %q", b.String(), want)
	}
}

// setStamp sets the link time stamp for one test.
func setStamp(t *testing.T, c, d string) {
	oc, od := commit, date
	commit, date = c, d
	t.Cleanup(func() { commit, date = oc, od })
}

func TestVersionStamp(t *testing.T) {
	setStamp(t, "0123456789abcdef0123", "2026-12-05")
	if got, want := versionLine(), version+" (0123456789ab, 2026-12-05)"; got != want {
		t.Errorf("versionLine() = %q, want %q", got, want)
	}
	setStamp(t, "0123456789abcdef0123+dirty", "2026-12-05")
	if got, want := versionLine(), version+" (0123456789ab+dirty, 2026-12-05)"; got != want {
		t.Errorf("versionLine() = %q, want %q", got, want)
	}
	if !strings.HasPrefix(version, "marmot ") {
		t.Errorf("version = %q, want the marmot prefix", version)
	}
}
