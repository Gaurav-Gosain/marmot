package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/spf13/pflag"
)

// TestUsageDocumentsCommands checks that docs/usage.md names every command
// and every flag that marmot has, so that a new flag cannot land without
// its documentation.
func TestUsageDocumentsCommands(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "usage.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	n := 0
	for _, c := range newRoot().Commands() {
		if c.Hidden || c.Name() == "help" || c.Name() == "completion" {
			continue
		}
		if !regexp.MustCompile("marmot " + regexp.QuoteMeta(c.Name()) + "\\b").MatchString(doc) {
			t.Errorf("docs/usage.md does not name the command marmot %s", c.Name())
		}
		c.Flags().VisitAll(func(f *pflag.Flag) {
			if f.Name == "help" {
				return
			}
			n++
			re := regexp.MustCompile("(?m)(^|[\\s\x60(\\[])-" + regexp.QuoteMeta(f.Name) + "($|[^\\w-])")
			if !re.MatchString(doc) {
				t.Errorf("docs/usage.md does not name the flag -%s of marmot %s (%s)", f.Name, c.Name(), f.Usage)
			}
		})
	}
	if n < 50 {
		t.Fatalf("found only %d flags: the command walk is broken", n)
	}
}
