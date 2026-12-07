package loader

import "github.com/Gaurav-Gosain/marmot/internal/hostmod"

// Host packages: see package hostmod. When Config.HostPackages is set, go
// list of a load reads the go.mod of hostmod.ModFile (-modfile).

// MissingHostPackage reports whether err, from a load without HostPackages,
// names a host package (web, its bindings, web/fetch, workers): the build
// can load again with HostPackages. A plain wasip1 program sets it only
// then, so a build that imports no host package loads as before.
func MissingHostPackage(err error) bool {
	return err != nil && hostmod.Missing(err.Error())
}

// MarmotModule is the module path of marmot.
const MarmotModule = hostmod.Module

// hostModFlag returns the -modfile go.mod for go list of a load, or "" when
// the build needs none (see above). A go.mod that cannot be read or
// written gives "": go list then reports the missing packages itself.
func hostModFlag(cfg Config) string {
	if !cfg.HostPackages {
		return ""
	}
	f, err := hostModFile(cfg)
	if err != nil {
		if cfg.Log != nil {
			cfg.Log("host packages: %v", err)
		}
		return ""
	}
	return f
}

// HostModFlag is the go.mod (or "") that go list of cfg gets as -modfile,
// for other go commands of the build that must resolve the same imports.
func HostModFlag(cfg Config) string {
	return hostModFlag(cfg)
}

func hostModFile(cfg Config) (string, error) {
	return hostmod.ModFile(cfg.Dir, cfg.Root, cfg.ModFlag)
}
