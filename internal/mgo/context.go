package mgo

import (
	"bytes"
	"go/build"
	"go/build/constraint"
	"io"
	"path/filepath"
	"runtime"
	"strings"
)

// Context is the build context of the type pass: the GOOS, GOARCH and
// build tags with which the go command selects the source files, as the
// build of the program selects them.
type Context struct {
	GOOS, GOARCH string
	Tags         []string
}

// String names the context as GOOS/GOARCH with its tags.
func (c Context) String() string {
	s := c.GOOS + "/" + c.GOARCH
	if len(c.Tags) > 0 {
		s += " -tags=" + strings.Join(c.Tags, ",")
	}
	return s
}

// Env returns env for the go command of the type pass in c: GOOS, GOARCH,
// the tags added to the last GOFLAGS of env, GOTOOLCHAIN=local, and
// GOCACHE when cache is not empty. The type pass runs the stock go
// command: it only asks for the types of the program's own code, which
// marmot's GOROOT does not change.
func (c Context) Env(env []string, cache string) []string {
	flags := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "GOFLAGS="); ok {
			flags = v
		}
	}
	out := append([]string{}, env...)
	out = append(out, "GOFLAGS="+strings.TrimSpace(flags+" -tags="+strings.Join(c.Tags, ",")),
		"GOOS="+c.GOOS, "GOARCH="+c.GOARCH, "GOTOOLCHAIN=local")
	if cache != "" {
		out = append(out, "GOCACHE="+cache)
	}
	return out
}

// Includes reports whether the go command selects the output of f in c:
// its file name (_GOOS and _GOARCH suffixes) and its //go:build line,
// which the output keeps, allow c.
func (c Context) Includes(f File) bool {
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH, ctx.BuildTags = c.GOOS, c.GOARCH, c.Tags
	ctx.CgoEnabled = ctx.CgoEnabled && c.GOOS == runtime.GOOS && c.GOARCH == runtime.GOARCH
	ctx.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(f.Src)), nil }
	ok, err := ctx.MatchFile(filepath.Dir(f.Name), filepath.Base(OutputName(f.Name)))
	return err != nil || ok // a file go/build cannot read: the type pass says why
}

// buildConstraint returns the expression of the //go:build line of src, or
// "" when it has none.
func buildConstraint(src []byte) string {
	for line := range strings.Lines(string(src)) {
		line = strings.TrimSpace(line)
		if constraint.IsGoBuild(line) {
			if x, err := constraint.Parse(line); err == nil {
				return x.String()
			}
			return strings.TrimSpace(strings.TrimPrefix(line, "//go:build"))
		}
		if strings.HasPrefix(line, "package ") {
			break
		}
	}
	return ""
}
