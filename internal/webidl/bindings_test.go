package webidl

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the generated bindings in place of checking them")

// TestWebGLBindings generates package web/webgl from WebGL 2's IDL and
// checks that the checked-in files match (go test -update writes them).
func TestWebGLBindings(t *testing.T) {
	out, err := Generate(WebGL, parseFile(t, "webgl1.idl"), parseFile(t, "webgl2.idl"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"../../web/webgl/webgl_gen.go":     out.Types,
		"../../web/webgl/webgl_gen_web.go": out.Methods,
		"../driver/web/webgl.mjs":          out.JS,
	}
	for path, want := range files {
		if *update {
			if err := os.WriteFile(path, want, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is out of date: run go test ./internal/webidl -run WebGLBindings -update", filepath.Base(path))
		}
	}
	// The core of a WebGL program is there.
	methods := string(out.Methods)
	for _, m := range []string{"CreateBuffer()", "BufferData(", "ShaderSource(", "CompileShader(", "GetShaderInfoLog(", "UseProgram(", "VertexAttribPointer(", "DrawArrays(", "Uniform4fv(", "UniformMatrix4fv(", "TexImage2D(", "ReadPixels(", "DrawingBufferWidth()", "BindVertexArray("} {
		if !strings.Contains(methods, m) {
			t.Errorf("no method %s", m)
		}
	}
	if len(out.Skipped) > 40 {
		t.Errorf("%d members skipped:\n%s", len(out.Skipped), strings.Join(out.Skipped, "\n"))
	}
	t.Logf("%d members skipped:\n%s", len(out.Skipped), strings.Join(out.Skipped, "\n"))
}
