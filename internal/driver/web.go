package driver

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
)

// app.mjs is the JavaScript side of -target web: it instantiates app.wasm
// in a page, starts main, and holds the WebGPU objects of package
// web/wgpu.
//
// It gets the output module (glue/output.mjs) in place of its
// marmot:output line.
//
//go:embed web/app.mjs
var webAppSrc string

var webAppMJS = withGlue(webAppSrc)

// The import modules that bindings generated from Web IDL use (package
// webidl): web/NAME.mjs for import module NAME. -target web writes the
// ones that app.wasm imports beside app.mjs, and app.mjs loads them.
//
//go:embed web/webgl.mjs
var webModules embed.FS

// index.html is the page that -target web writes when DIR has none: a
// canvas that fills the window and a script that runs app.mjs.
//
//go:embed web/index.html
var webIndexHTML string

// reactorMode reports whether build mode m links a wasip1 reactor
// (_initialize in place of _start): -buildmode=c-shared, -target workers
// and -target web.
func reactorMode(m string) bool {
	return m == "c-shared" || m == "workers" || m == "web" || m == jsBuildMode
}

// buildWeb implements -target web: the program as a wasip1 reactor in
// DIR/app.wasm, with DIR/app.mjs beside it and DIR/index.html when DIR has
// none. DIR is -o (default web). The reactor runs the package initializers
// only; app.mjs then calls marmot_web_start (package web), which runs main
// in a goroutine so that main can wait for the browser.
func buildWeb(cfg Config) (string, error) {
	// -emit mlir, llvm or obj: that file of the program as -target web
	// builds it (a wasip1 reactor with package web's imports), and no page.
	if cfg.Emit != "" && cfg.Emit != "exe" {
		cfg.Target = "wasip1/wasm"
		cfg.BuildMode = "web"
		b, err := build1(cfg)
		if err != nil {
			return "", err
		}
		return b.out, nil
	}
	dir := cfg.Output
	if dir == "" {
		dir = "web"
	}
	if strings.HasSuffix(dir, ".wasm") {
		return "", fmt.Errorf("-target web: -o names a directory (app.wasm, app.mjs and index.html go there), not %s", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	cfg.Target = "wasip1/wasm"
	cfg.BuildMode = "web"
	cfg.Output = filepath.Join(dir, "app.wasm")
	b, err := build1(cfg)
	if err != nil {
		return "", err
	}
	app, err := webApp(cfg.Output, dir)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "app.mjs"), app, 0o644); err != nil {
		return "", err
	}
	index := filepath.Join(dir, "index.html")
	if !fileExists(index) {
		title := filepath.Base(cfg.Dir)
		if cfg.Dir == "" || cfg.Dir == "." {
			if wd, err := os.Getwd(); err == nil {
				title = filepath.Base(wd)
			}
		}
		page := strings.Replace(webIndexHTML, "TITLE", htmlEscape(title), 1)
		if err := os.WriteFile(index, []byte(page), 0o644); err != nil {
			return "", err
		}
	}
	return b.out, nil
}

// webApp returns app.mjs for the program in wasm, and writes to dir the
// import modules (webModules) that it imports. app.mjs loads each one at
// the marmot:imports and marmot:modules lines. A program that imports none
// gets app.mjs as it is.
func webApp(wasm, dir string) ([]byte, error) {
	b, err := os.ReadFile(wasm)
	if err != nil {
		return nil, err
	}
	mods, err := wasmfile.ImportModules(b)
	if err != nil {
		return nil, fmt.Errorf("-target web: %s: %v", wasm, err)
	}
	app := string(webAppMJS)
	for _, m := range mods {
		src, err := webModules.ReadFile("web/" + m + ".mjs")
		if err != nil {
			continue // a module of app.mjs itself, or of options.imports
		}
		if err := os.WriteFile(filepath.Join(dir, m+".mjs"), src, 0o644); err != nil {
			return nil, err
		}
		app = strings.Replace(app, "// marmot:imports\n", fmt.Sprintf("// marmot:imports\nimport { imports as module_%s } from \"./%s.mjs\";\n", m, m), 1)
		app = strings.Replace(app, "    // marmot:modules\n", fmt.Sprintf("    // marmot:modules\n    %s: rt.guarded(%q, module_%s(rt)),\n", m, m, m), 1)
	}
	return []byte(app), nil
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;").Replace(s)
}
