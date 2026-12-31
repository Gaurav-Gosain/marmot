package main

import (
	"flag"
	"os"
	"slices"
	"strings"
)

// goflagsNames are the flags that build and run take from GOFLAGS. They mean the same to marmot as
// to the go command. The other entries of GOFLAGS are for the go command alone.
var goflagsNames = []string{"buildvcs", "mod", "tags", "trimpath"}

// applyGOFLAGS sets the flags of fs that GOFLAGS names and the command line does not, as the go
// command does. fs is parsed already.
func applyGOFLAGS(fs *flag.FlagSet) error {
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	for _, entry := range strings.Fields(os.Getenv("GOFLAGS")) {
		name, value, ok := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(entry, "-"), "-"), "=")
		if !slices.Contains(goflagsNames, name) || given[name] {
			continue
		}
		if !ok {
			value = "true"
		}
		if err := fs.Set(name, value); err != nil {
			return err
		}
	}
	return nil
}
