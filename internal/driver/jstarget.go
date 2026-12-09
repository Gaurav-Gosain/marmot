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
	cfg.Target = "wasip1/wasm"
	cfg.BuildMode = jsBuildMode
	b, err := build1(cfg)
	if err != nil {
		return "", err
	}
	return b.out, nil
}

// srcGOOS is the GOOS that selects the program's source files and that
// runtime.GOOS reports: js for the js target, else the target's GOOS.
func (b *build) srcGOOS() string {
	if b.cfg.BuildMode == jsBuildMode {
		return "js"
	}
	return b.goos
}
