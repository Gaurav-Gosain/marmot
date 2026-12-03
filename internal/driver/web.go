package driver

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// app.mjs is the JavaScript side of -target web: it instantiates app.wasm
// in a page, starts main, and holds the WebGPU objects of package
// web/wgpu.
//
//go:embed web/app.mjs
var webAppMJS []byte

// index.html is the page that -target web writes when DIR has none: a
// canvas that fills the window and a script that runs app.mjs.
//
//go:embed web/index.html
var webIndexHTML string

// reactorMode reports whether build mode m links a wasip1 reactor
// (_initialize in place of _start): -buildmode=c-shared, -target workers
// and -target web.
func reactorMode(m string) bool {
	return m == "c-shared" || m == "workers" || m == "web"
}

// buildWeb implements -target web: the program as a wasip1 reactor in
// DIR/app.wasm, with DIR/app.mjs beside it and DIR/index.html when DIR has
// none. DIR is -o (default web). The reactor runs the package initializers
// only; app.mjs then calls marmot_web_start (package web), which runs main
// in a goroutine so that main can wait for the browser.
func buildWeb(cfg Config) (string, error) {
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
	if err := os.WriteFile(filepath.Join(dir, "app.mjs"), webAppMJS, 0o644); err != nil {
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

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;").Replace(s)
}
