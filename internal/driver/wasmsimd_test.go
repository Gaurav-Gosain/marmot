package driver

import "testing"

// TestWasmSIMD checks when a build passes -mattr=+simd128 to the backend:
// only for wasm with MARMOT_WASM_SIMD=1, and not over a -mattr of
// MARMOT_BACKEND_FLAGS.
func TestWasmSIMD(t *testing.T) {
	for _, c := range []struct {
		goarch, simd, flags string
		want                bool
	}{
		{"wasm", "1", "", true},
		{"wasm", "", "", false},
		{"wasm", "0", "", false},
		{"amd64", "1", "", false},
		{"wasm", "1", "-mattr=+simd128,+relaxed-simd", false},
		{"wasm", "1", "-loops-remarks", true},
	} {
		t.Setenv("MARMOT_WASM_SIMD", c.simd)
		t.Setenv("MARMOT_BACKEND_FLAGS", c.flags)
		b := &build{goarch: c.goarch}
		if got := b.wasmSIMD(); got != c.want {
			t.Errorf("goarch %s, MARMOT_WASM_SIMD=%q, MARMOT_BACKEND_FLAGS=%q: wasmSIMD %v, want %v", c.goarch, c.simd, c.flags, got, c.want)
		}
	}
}
