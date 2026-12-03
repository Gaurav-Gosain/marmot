package webidl

import (
	"os"
	"strings"
	"testing"
)

func parseFile(t *testing.T, name string) *File {
	t.Helper()
	src, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(string(src))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func member(t *testing.T, f *File, iface, name string) *Member {
	t.Helper()
	for _, d := range f.Lookup(iface) {
		for _, m := range d.Members {
			if m.Name == name {
				return m
			}
		}
	}
	t.Fatalf("%s has no member %s", iface, name)
	return nil
}

// TestWebGPU parses WebGPU's IDL (w3c/webref ed/idl/webgpu.idl) and checks
// the shapes that the bindings depend on.
func TestWebGPU(t *testing.T) {
	f := parseFile(t, "webgpu.idl")
	counts := map[string]int{}
	promises := 0
	for _, d := range f.Defs {
		counts[d.Kind]++
		for _, m := range d.Members {
			if m.Type != nil && m.Type.Generic == "Promise" {
				promises++
			}
		}
	}
	if counts["interface"] < 30 || counts["dictionary"] < 50 || counts["enum"] < 20 {
		t.Errorf("counts %v: want at least 30 interfaces, 50 dictionaries, 20 enums", counts)
	}
	if promises != 9 {
		t.Errorf("%d promise members, want 9", promises)
	}

	cb := member(t, f, "GPUDevice", "createBuffer")
	if cb.Kind != "operation" || cb.Type.Name != "GPUBuffer" || len(cb.Args) != 1 || cb.Args[0].Type.Name != "GPUBufferDescriptor" {
		t.Errorf("createBuffer: %+v", cb)
	}
	ma := member(t, f, "GPUBuffer", "mapAsync")
	if ma.Type.String() != "Promise<undefined>" || len(ma.Args) != 3 || !ma.Args[1].Optional || ma.Args[1].Default != "0" {
		t.Errorf("mapAsync: %s with %d args", ma.Type, len(ma.Args))
	}
	wb := member(t, f, "GPUQueue", "writeBuffer")
	if len(wb.Args) != 5 || wb.Args[2].Type.Name != "AllowSharedBufferSource" {
		t.Errorf("writeBuffer args: %d, data %v", len(wb.Args), wb.Args[2].Type)
	}

	bd := f.Lookup("GPUBufferDescriptor")
	if len(bd) != 1 || bd[0].Inherits != "GPUObjectDescriptorBase" {
		t.Fatalf("GPUBufferDescriptor: %+v", bd)
	}
	size := member(t, f, "GPUBufferDescriptor", "size")
	if !size.Required || size.Type.Name != "GPUSize64" {
		t.Errorf("size: %+v", size)
	}
	mac := member(t, f, "GPUBufferDescriptor", "mappedAtCreation")
	if mac.Default != "false" {
		t.Errorf("mappedAtCreation default %q", mac.Default)
	}
	var formats *Def
	for _, d := range f.Lookup("GPUTextureFormat") {
		formats = d
	}
	if formats == nil || formats.Kind != "enum" || !strings.Contains(strings.Join(formats.Values, " "), "bgra8unorm") {
		t.Errorf("GPUTextureFormat: %+v", formats)
	}
	var sz *Def
	for _, d := range f.Lookup("GPUSize64") {
		sz = d
	}
	if sz == nil || sz.Kind != "typedef" || sz.Type.Name != "unsigned long long" || len(sz.Type.Ext) != 1 || sz.Type.Ext[0] != "EnforceRange" {
		t.Errorf("GPUSize64: %+v", sz)
	}
	inc := 0
	for _, d := range f.Defs {
		if d.Kind == "includes" && d.Target == "GPUObjectBase" {
			inc++
		}
	}
	if inc < 20 {
		t.Errorf("%d interfaces include GPUObjectBase, want at least 20", inc)
	}
}

// TestWebGL parses WebGL 1 and 2 (webgl1.idl, webgl2.idl).
func TestWebGL(t *testing.T) {
	f1 := parseFile(t, "webgl1.idl")
	f2 := parseFile(t, "webgl2.idl")
	draw := member(t, f1, "WebGLRenderingContextBase", "drawArrays")
	if len(draw.Args) != 3 || draw.Args[0].Type.Name != "GLenum" {
		t.Errorf("drawArrays: %+v", draw)
	}
	consts := 0
	for _, d := range f1.Lookup("WebGLRenderingContextBase") {
		for _, m := range d.Members {
			if m.Kind == "const" {
				consts++
			}
		}
	}
	if consts < 250 {
		t.Errorf("%d WebGL 1 constants, want at least 250", consts)
	}
	bd := 0
	for _, d := range f2.Lookup("WebGL2RenderingContextOverloads") {
		for _, m := range d.Members {
			if m.Name == "bufferData" {
				bd++
			}
		}
	}
	if bd < 3 {
		t.Errorf("%d bufferData overloads in WebGL 2, want at least 3", bd)
	}
}

func TestParseErrors(t *testing.T) {
	for _, src := range []string{
		"interface A { attribute long x; ", // no closing brace
		"enum E { 1 };",
		"interface A { iterable<long>; };",
		"frob A;",
	} {
		if _, err := Parse(src); err == nil {
			t.Errorf("Parse(%q): no error", src)
		}
	}
}

func TestTypes(t *testing.T) {
	f, err := Parse("typedef (sequence<[EnforceRange] unsigned long> or GPUExtent3DDict)? X; typedef record<DOMString, long long> R; typedef unrestricted double D;")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"(sequence<unsigned long> or GPUExtent3DDict)?", "record<DOMString, long long>", "unrestricted double"} {
		if got := f.Defs[i].Type.String(); got != want {
			t.Errorf("type %d: %s, want %s", i, got, want)
		}
	}
}
