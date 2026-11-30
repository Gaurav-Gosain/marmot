package driver

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/loader"
)

// asmLinkError names the Go assembly behind a failed link: a function
// declared without a Go body and written in a .s file, which marmot does
// not build, is an undefined symbol at the link (fzf: algo.IndexByteTwo in
// indexbyte2_arm64.s). The note comes first and says that the purego and
// noasm tags do not help: marmot builds with them already, so the package
// has no pure Go version of the function.
func asmLinkError(err error, fs []loader.AsmFunc) error {
	if err == nil || len(fs) == 0 {
		return err
	}
	msg := err.Error()
	var notes []string
	seen := map[string]bool{}
	for _, f := range fs {
		q := f.Pkg + "." + f.Name
		if seen[q] || !strings.Contains(msg, q) {
			continue
		}
		seen[q] = true
		notes = append(notes, fmt.Sprintf("%s: %s is written in Go assembly (%s), and marmot does not build assembly files.", filepath.Base(f.File), q, f.File))
	}
	if len(notes) == 0 {
		return err
	}
	notes = append(notes, "marmot already builds with the purego and noasm tags, so these packages have no pure Go version of the functions. Use a version of the module with a pure Go fallback, or ask its maintainers for one.")
	return fmt.Errorf("%s\n%w", strings.Join(notes, "\n"), err)
}
