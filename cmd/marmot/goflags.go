package main

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/cgo"
)

// goflagsNames are the flags that build and run take from GOFLAGS. They mean the same to marmot as
// to the go command. The other entries of GOFLAGS are for the go command alone.
var goflagsNames = []string{"buildvcs", "mod", "tags", "trimpath"}

// applyGOFLAGS sets the flags of fs that GOFLAGS names and the command line does not, as the go
// command does. fs is parsed already.
func applyGOFLAGS(fs *flag.FlagSet) error {
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	entries, err := cgo.SplitFlags(os.Getenv("GOFLAGS"))
	if err != nil {
		return fmt.Errorf("GOFLAGS: %w", err)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry, "-") {
			return fmt.Errorf("GOFLAGS contains %q. Start each flag with a hyphen.", entry)
		}
		name, value, ok := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(entry, "-"), "-"), "=")
		if !slices.Contains(goflagsNames, name) || given[name] {
			continue
		}
		if !ok {
			if name == "tags" || name == "mod" {
				return fmt.Errorf("GOFLAGS has no value for -%s. Use -%s=value.", name, name)
			}
			value = "true"
		}
		if name == "tags" && strings.ContainsAny(value, " '") {
			tags, err := cgo.SplitFlags(value)
			if err != nil {
				return fmt.Errorf("GOFLAGS -tags: %w", err)
			}
			value = strings.Join(tags, ",")
		}
		if err := fs.Set(name, value); err != nil {
			return err
		}
	}
	return nil
}
