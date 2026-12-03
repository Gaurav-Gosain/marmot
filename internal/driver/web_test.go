package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
)

// webApp loads a generated import module only when app.wasm imports it,
// and leaves app.mjs as it is otherwise.
func TestWebAppModules(t *testing.T) {
	module := func(mods ...string) []byte {
		var imp []byte
		imp = append(imp, byte(len(mods)))
		for _, m := range mods {
			imp = append(imp, byte(len(m)))
			imp = append(imp, m...)
			imp = append(imp, 1, 'f', 0, 0)
		}
		return wasmfile.Encode([]wasmfile.Section{{ID: wasmfile.SecImport, Data: imp}})
	}
	for _, tc := range []struct {
		mods   []string
		loaded bool
	}{
		{[]string{"wasi_snapshot_preview1", "web", "wgpu"}, false},
		{[]string{"wasi_snapshot_preview1", "webgl", "web"}, true},
	} {
		dir := t.TempDir()
		wasm := filepath.Join(dir, "app.wasm")
		if err := os.WriteFile(wasm, module(tc.mods...), 0o644); err != nil {
			t.Fatal(err)
		}
		app, err := webApp(wasm, dir)
		if err != nil {
			t.Fatal(err)
		}
		_, statErr := os.Stat(filepath.Join(dir, "webgl.mjs"))
		if !tc.loaded {
			if string(app) != string(webAppMJS) || statErr == nil {
				t.Errorf("%v: app.mjs changed or webgl.mjs written", tc.mods)
			}
			continue
		}
		s := string(app)
		if statErr != nil || !strings.Contains(s, "import { imports as module_webgl } from \"./webgl.mjs\";") || !strings.Contains(s, "webgl: rt.guarded(\"webgl\", module_webgl(rt)),") {
			t.Errorf("%v: webgl not loaded (%v)", tc.mods, statErr)
		}
	}
}
