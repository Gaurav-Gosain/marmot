package driver

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/loader"
	"github.com/Gaurav-Gosain/marmot/internal/mgo"
)

// withMgoErrors puts the gen errors of .mgo files in front of a failed
// load: a file with gen errors is missing from the overlay, so its
// package fails to load for a reason only the gen errors show. When the
// load succeeds, the build did not need those packages.
func (b *build) withMgoErrors(err error) error {
	el, ok := b.mgoErrs.(mgo.ErrorList)
	if err == nil || !ok {
		return err
	}
	// A package of only .mgo files whose files all failed has no Go
	// files: the gen errors say why.
	dirs := map[string]bool{}
	for _, e := range el {
		dirs[filepath.Dir(e.File)] = true
	}
	var keep []string
	for _, line := range strings.Split(err.Error(), "\n") {
		if _, dir, ok := strings.Cut(line, "no Go files in "); ok && dirs[filepath.Clean(strings.TrimSpace(dir))] {
			continue
		}
		keep = append(keep, line)
	}
	if len(keep) == 0 {
		return el
	}
	return fmt.Errorf("%v\n%s", el, strings.Join(keep, "\n"))
}

// toolID identifies the running marmot binary: a gen fix never reuses an
// answer of an older binary.
func toolID() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	st, err := os.Stat(exe)
	if err != nil {
		return exe
	}
	return fmt.Sprintf("%s %d %d", exe, st.Size(), st.ModTime().UnixNano())
}

// mgoOverlay lowers the .mgo files of the module (MARMOT_MGO=1) and adds
// the outputs to the build overlay, where they replace any NAME.mgo.go on
// disk. A build with an overlay is neither stamped nor incremental, so a
// module with .mgo files always gets a full build for now.
func (b *build) mgoOverlay() error {
	dir := b.cfg.Dir
	if dir == "" {
		dir = "."
	}
	// The type pass runs the stock go command: it only asks how many
	// results a call has, which marmot's GOROOT does not change.
	env := append(os.Environ(),
		"GOFLAGS="+strings.TrimSpace(os.Getenv("GOFLAGS")+" -tags="+strings.Join(b.loaderTags(), ",")),
		"GOCACHE="+loader.GoCache(b.cfg.Root),
		"GOOS="+b.srcGOOS(), "GOARCH="+b.goarch, "GOTOOLCHAIN=local")
	// The type pass answers are cached by content (mgo.CachedArity); the
	// salt holds the marmot binary, the target and the tags.
	salt := fmt.Sprintf("%s %s %s %v", toolID(), b.srcGOOS(), b.goarch, b.loaderTags())
	over, errs, err := mgo.ModuleOverlay(dir, b.cfg.Root, b.cfg.Patterns, env, filepath.Join(b.cfg.Root, "build", "cache", "mgo"), salt)
	if err != nil {
		return err
	}
	if errs != nil {
		b.mgoErrs = errs
	}
	if len(over) == 0 {
		return nil
	}
	all := maps.Clone(b.cfg.Overlay)
	if all == nil {
		all = map[string][]byte{}
	}
	for name, src := range over {
		if _, ok := all[name]; !ok {
			all[name] = src
		}
	}
	b.cfg.Overlay = all
	b.logf("mgo: %d lowered files in the overlay", len(over))
	return nil
}
