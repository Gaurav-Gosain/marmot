package driver

// -target js/wasm (or -target js): a GOOS=js program. Packages outside
// GOROOT build as GOOS=js (build constraints, file names and runtime.GOOS
// say js); std keeps marmot's wasip1 system layer (loader/jsroot.go). The
// code generation, the runtime and the link are those of wasip1/wasm: the
// program links as a wasip1 reactor, as -target web does, and every package
// gets the build tag marmot_js.

// jsBuildMode is the build mode that marks the js target inside build1.
const jsBuildMode = "js"

// isJSTarget reports whether t names the js target.
func isJSTarget(t string) bool { return t == "js/wasm" || t == "js" }

// buildJS implements -target js/wasm: the program as -target wasip1/wasm
// builds it, as a reactor, with the GOOS of the sources js.
func buildJS(cfg Config) (string, error) {
	b, err := build1(jsConfig(cfg))
	if err != nil {
		return "", err
	}
	return b.out, nil
}

// jsConfig is cfg for the js target inside build1: wasip1/wasm code and link,
// and the build mode that marks the js target.
func jsConfig(cfg Config) Config {
	cfg.Target = "wasip1/wasm"
	cfg.BuildMode = jsBuildMode
	return cfg
}

// ResolveTarget is the target a build with -target t uses: t, or when t is
// empty the target of GOOS and GOARCH in the environment ("" for the host).
func ResolveTarget(t string) string {
	if t == "" {
		return envTarget()
	}
	return t
}

// IsJSTarget reports whether target t (as ResolveTarget returns it) is the
// js target, whose programs run under a JavaScript host.
func IsJSTarget(t string) bool { return isJSTarget(t) }

// jsTestCallers reports whether the link takes the host's stack imports
// (marmot.callers, marmot.pcln) because the build is a js/wasm test binary.
func (b *build) jsTestCallers() bool {
	return b.cfg.BuildMode == jsBuildMode && b.cfg.Test
}

// srcGOOS is the GOOS that selects the program's source files and that
// runtime.GOOS reports: js for the js target, else the target's GOOS.
func (b *build) srcGOOS() string {
	if b.cfg.BuildMode == jsBuildMode {
		return "js"
	}
	return b.goos
}
