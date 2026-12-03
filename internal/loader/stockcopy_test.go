package loader

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// stockCopyMark marks a lib/src file that is the stock file of the same
// path with only its //go:build line changed.
const stockCopyMark = "// marmot: a copy of the stock file except its build line"

// TestStockCopies checks every lib/src file marked as a stock copy against
// the toolchain's file: a new Go release that changes the stock file must
// change the copy too, or lib/src silently keeps the old code.
func TestStockCopies(t *testing.T) {
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Skip("no go command")
	}
	goroot := strings.TrimSpace(string(out))
	libSrc := filepath.Join("..", "..", "lib", "src")
	n := 0
	err = filepath.WalkDir(libSrc, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(b), stockCopyMark) {
			return err
		}
		n++
		rel, _ := filepath.Rel(libSrc, p)
		stock, err := os.ReadFile(filepath.Join(goroot, "src", rel))
		if err != nil {
			t.Errorf("%s: no stock file: %v", rel, err)
			return nil
		}
		if a, b := stockNormal(string(b)), stockNormal(string(stock)); a != b {
			t.Errorf("%s differs from the stock file of %s beyond its build line", rel, goroot)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Error("no stock copies found (lib/src/net/http/roundtrip.go is one)")
	}
}

// stockNormal drops build lines and the mark, and blank lines next to
// each other.
func stockNormal(s string) string {
	var b strings.Builder
	blank := false
	for line := range strings.SplitSeq(s, "\n") {
		if strings.HasPrefix(line, "//go:build ") || line == stockCopyMark {
			continue
		}
		if strings.TrimSpace(line) == "" {
			if blank {
				continue
			}
			blank = true
		} else {
			blank = false
		}
		b.WriteString(line + "\n")
	}
	return strings.TrimSpace(b.String())
}
