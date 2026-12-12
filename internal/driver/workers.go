package driver

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// worker.mjs is the JavaScript side of -target workers: an ES module
// Worker that instantiates app.wasm once per isolate and sends every
// request to Go (package workers).
//
// The glue gets the output module (glue/output.mjs) in place of its
// marmot:output line.
//
//go:embed workers/worker.mjs
var workerSrc string

var workerMJS = withGlue(workerSrc)

// workersCompatDate is the compatibility date of the wrangler.jsonc that
// -target workers writes.
const workersCompatDate = "2025-09-01"

// buildWorkers implements -target workers: the program as a wasip1 reactor
// that runs main (which registers its handlers with workers.Serve), in
// DIR/app.wasm, with DIR/worker.mjs beside it. DIR is -o (default dist).
// A wrangler.jsonc that names DIR/worker.mjs is written in DIR's parent
// directory when there is none (with the default DIR, the current
// directory).
func buildWorkers(cfg Config) (string, error) {
	dir := cfg.Output
	if dir == "" {
		dir = "dist"
	}
	if strings.HasSuffix(dir, ".wasm") {
		return "", fmt.Errorf("-target workers: -o names a directory (app.wasm and worker.mjs go there), not %s", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	cfg.Target = "wasip1/wasm"
	cfg.BuildMode = "workers"
	cfg.Output = filepath.Join(dir, "app.wasm")
	b, err := build1(cfg)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "worker.mjs"), workerMJS, 0o644); err != nil {
		return "", err
	}
	if err := writeWranglerConfig(dir, cfg.Dir); err != nil {
		return "", err
	}
	return b.out, nil
}

// writeWranglerConfig writes wrangler.jsonc in the parent directory of dir
// unless a wrangler configuration is there: the Worker's name (the package
// directory's name), main (worker.mjs in dir, relative to the file), a
// compatibility date and the compatibility flags worker.mjs uses.
func writeWranglerConfig(dir, pkgDir string) error {
	at := filepath.Dir(filepath.Clean(dir))
	for _, n := range []string{"wrangler.jsonc", "wrangler.json", "wrangler.toml"} {
		if fileExists(filepath.Join(at, n)) {
			return nil
		}
	}
	name := filepath.Base(pkgDir)
	if pkgDir == "" || pkgDir == "." {
		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		name = filepath.Base(wd)
	}
	name = workerName(name)
	main := filepath.Base(filepath.Clean(dir)) + "/worker.mjs"
	// enable_request_signal: request.signal aborts when the client goes
	// away, and worker.mjs then cancels the request's context in Go.
	text := fmt.Sprintf("// Written by marmot build -target workers. marmot does not change it again.\n{\n  \"name\": %q,\n  \"main\": %q,\n  \"compatibility_date\": %q,\n  \"compatibility_flags\": [\"enable_request_signal\"]\n}\n", name, main, workersCompatDate)
	return os.WriteFile(filepath.Join(at, "wrangler.jsonc"), []byte(text), 0o644)
}

// workerName makes s a valid Worker name: lower case letters, digits and
// dashes.
func workerName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	n := strings.Trim(b.String(), "-")
	if n == "" {
		return "app"
	}
	return n
}
