package driver

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"github.com/Gaurav-Gosain/marmot/internal/loader"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
	"github.com/Gaurav-Gosain/marmot/internal/specialize"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

// Incremental builds. A dev build parses, type checks and builds SSA only
// for the packages whose module is not in the MLIR cache; the others are
// imported from cached export data (loader.Config.Incremental) and their
// cached modules are reused. For that, the code generated for a package
// may not depend on whole-program facts (method pruning, dead globals,
// devirtualization): codegen.Options.Separate turns those off, and the
// module key covers only the package's sources, its dependencies' sources
// and the configuration (moduleKey).
//
//	MARMOT_INCREMENTAL=0  load every package from source

// errIncrementalMiss reports that the module of a package loaded without
// syntax was not in the cache after all (removed during the build).
var errIncrementalMiss = errors.New("incremental: cached module missing")

// testIncrementalMiss, for TestIncrementalMissSameExe only: with
// MARMOT_TEST_INCREMENTAL_MISS=n, the first n tries of build1 fail with
// errIncrementalMiss, as when a cached module is removed during the build.
func testIncrementalMiss() int {
	n, _ := strconv.Atoi(os.Getenv("MARMOT_TEST_INCREMENTAL_MISS"))
	return n
}

// incremental reports whether this build may load packages from export
// data.
func (b *build) incremental() bool {
	if os.Getenv("MARMOT_INCREMENTAL") == "0" {
		return false
	}
	// An init snapshot needs every package from source: its table lists
	// each package's variables, unexported ones included, and its analysis
	// reads the function bodies of the start packages. Export data has
	// neither.
	if b.initSnapshot() {
		return false
	}
	if b.frontEnd() {
		return true
	}
	if wasmWhole(b.goarch) {
		return false
	}
	c := b.cfg
	// -nocache keeps this mode, with a types cache of its own in the work
	// directory (typesCache), so its output is that of a cold cached build.
	return !c.Release && !b.wpo() && c.Dialect != "go" && !c.Test &&
		(c.Emit == "exe" || c.Emit == "obj") && !specialize.Enabled(false)
}

// wasmWhole reports whether a wasm build loads every package from source
// (MARMOT_WASM_WHOLE=1): the whole program front end prunes the methods no
// interface call uses, drops dead globals and devirtualizes in dev and -O 2
// too. A -O 2 Bubble Tea module goes from 4.6 MB to 3.1 MB; the build reuses
// no cached package. Off by default (opt-in before a flip).
func wasmWhole(goarch string) bool {
	return goarch == "wasm" && os.Getenv("MARMOT_WASM_WHOLE") == "1"
}

// progFlagsPath holds the program flags of the last incremental build of
// this configuration.
func (b *build) progFlagsPath() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%q\n%s/%s\n", b.cfg.Dir, b.cfg.Patterns, b.srcGOOS(), b.goarch)
	return filepath.Join(b.typesCache(), "flags-"+hex.EncodeToString(h.Sum(nil))[:24])
}

// lastProgFlags returns the program flags the previous build found.
func (b *build) lastProgFlags() string {
	data, err := os.ReadFile(b.progFlagsPath())
	if err != nil {
		return "unknown"
	}
	return string(data)
}

// progFlags computes the program flags from every package's facts. They
// are part of every module key (moduleKey), so they name each whole-program
// fact that changes a module's code or data: hr, the program has package
// reflect, decides whether a module lists its type descriptors in the type
// link table (codegen emitTypelinks); a module cached by a program without
// reflect has none, and reflect.MapOf in a program that reused it built a
// second map[string]int.
func progFlags(lp *loader.Program) (s string, keepExported, reflectCall bool) {
	hasReflect := false
	for path, ip := range lp.Incremental {
		if path == "reflect" {
			hasReflect = true
		}
		if f := ip.Facts; f != nil {
			keepExported = keepExported || f.MethodLookup
			reflectCall = reflectCall || f.ReflectCall
		}
	}
	return fmt.Sprintf("ke=%v rc=%v hr=%v", keepExported, reflectCall, hasReflect), keepExported, reflectCall
}

// checkProgFlags sets the program flags of the loaded program. When they
// are not those the load assumed, packages loaded from export data may lack
// a module under the new keys: checkIncremental then fails and the build
// runs again.
func (b *build) checkProgFlags(lp *loader.Program) (keepExported, reflectCall bool) {
	s, ke, rc := progFlags(lp)
	if s != b.progFlags {
		b.logf("program flags %s (assumed %s)", s, b.progFlags)
		if err := os.MkdirAll(b.typesCache(), 0o755); err != nil {
			b.logf("program flags: %v", err)
		} else if err := loader.WriteAtomic(b.progFlagsPath(), []byte(s)); err != nil {
			b.logf("program flags: %v", err)
		}
		b.progFlags = s
	}
	return ke, rc
}

// A main module package can also be an external dependency in a build
// sharing the cache. The PC tool can be absent in one of those builds.
func (b *build) userPartKey(p *packages.Package, k string) string {
	if os.Getenv("MARMOT_USER_PART") == "1" && b.instancePart() {
		if mainModule(p) {
			k += "-user"
		}
		// A dependency can also contain a literal path that needs escaping.
		if b.relativeLines() {
			k += "-rel"
		}
	}
	return k
}

// moduleCached reports whether the module of p, whose loader ModBase is
// base, is in the MLIR cache.
func (b *build) moduleCached(p *packages.Package, base string) bool {
	if p.PkgPath == "command-line-arguments" || base == "" {
		return false
	}
	k := b.moduleKeyFromSource(p)
	if apiKeys {
		k = b.moduleKey(base)
	}
	k = b.userPartKey(p, k)
	return rootdir.Use(b.cfg.Root, filepath.Join(b.cfg.Root, "build", "cache", "mlir", k+".mlir"))
}

// typesCache is the export data and go list cache of incremental loads.
func (b *build) typesCache() string {
	if b.cfg.NoCache && b.work != "" {
		return filepath.Join(b.work, "types") // -nocache: nothing from earlier builds
	}
	return filepath.Join(b.cfg.Root, "build", "cache", "types")
}

// incrementalConfig sets up cfg for an incremental load.
func (b *build) incrementalConfig(cfg *loader.Config) {
	cfg.Incremental = true
	b.progFlags = b.lastProgFlags()
	cfg.CacheDir = b.typesCache()
	// Runtime's export data keeps its unexported names (rtexport), which
	// code generation looks up, so it loads from export data like the rest.
	cfg.NeedSource = func(p *packages.Package, base string) bool {
		return b.tagSource[p.PkgPath] || !b.moduleCached(p, base)
	}
	if b.frontEnd() {
		// Only the program's own packages from source; std from its export data.
		cfg.NeedSource = func(p *packages.Package, _ string) bool { return mainModule(p) }
	}
	if b.allSource || checkEscTags() {
		// MARMOT_CHECK_ESC_TAGS compares with a whole program analysis,
		// which needs every body.
		cfg.NeedSource = func(*packages.Package, string) bool { return true }
	}
}

// frontEnd: MARMOT_FRONTEND=1 with -emit mlir, the browser playground's build (no backend):
// the standard library from export data (an incremental load), and only the root package's
// module generated. Its MLIR is the separate compilation's, as dev builds have it.
func (b *build) frontEnd() bool { return b.cfg.Emit == "mlir" && os.Getenv("MARMOT_FRONTEND") == "1" }

// mainModule reports whether p is the program's own: named files or the main module.
func mainModule(p *packages.Package) bool {
	return p.PkgPath == "command-line-arguments" || p.Module != nil && p.Module.Main
}

// incrementalFacts returns the facts of the packages loaded without syntax
// or without their bodies.
func incrementalFacts(lp *loader.Program) map[string]*loader.Facts {
	if lp.Incremental == nil {
		return nil
	}
	out := map[string]*loader.Facts{}
	for path, ip := range lp.Incremental {
		if (!ip.FromSource || ip.GenericOnly) && ip.Facts != nil {
			out[path] = ip.Facts
		}
	}
	return out
}

// checkIncremental fails with errIncrementalMiss when a package loaded
// without syntax has no module (its cached module was removed).
func (b *build) checkIncremental(lp *loader.Program, pkgs []*ssa.Package, mods []codegen.Module) error {
	if lp.Incremental == nil {
		return nil
	}
	if b.try < testIncrementalMiss() {
		return fmt.Errorf("%w: MARMOT_TEST_INCREMENTAL_MISS", errIncrementalMiss)
	}
	for i, sp := range pkgs {
		if mods[i].Path != "" || mods[i].Text != nil {
			continue
		}
		if ip := lp.Incremental[sp.Pkg.Path()]; ip != nil && (!ip.FromSource || ip.GenericOnly) {
			return fmt.Errorf("%w: %s", errIncrementalMiss, sp.Pkg.Path())
		}
	}
	return nil
}
