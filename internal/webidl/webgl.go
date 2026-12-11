package webidl

// WebGL generates package web/webgl from WebGL 2 (webgl1.idl and
// webgl2.idl in testdata, from w3c/webref): TestWebGLBindings writes or
// checks web/webgl/webgl_gen.go, web/webgl/webgl_gen_web.go, the host
// stubs web/webgl/webgl_gen_other.go and internal/driver/web/webgl.mjs.
var WebGL = Config{
	Package:    "webgl",
	Module:     "webgl",
	Root:       "WebGL2RenderingContext",
	RootGo:     "Context",
	TrimPrefix: "WebGL",
	BuildTag:   "marmot_web && wasip1",
	Overloads: map[string][]string{
		// WebGL 2 keeps the WebGL 1 forms and adds forms that read from a
		// bound pixel buffer (Offset) or from part of an array. A form
		// with a TexImageSource (an image or a video) is left out.
		"bufferData":              {"BufferDataSize", "BufferData", ""},
		"bufferSubData":           {"BufferSubData", ""},
		"texImage2D":              {"TexImage2D", "", "TexImage2DOffset", "", ""},
		"texSubImage2D":           {"TexSubImage2D", "", "TexSubImage2DOffset", "", ""},
		"compressedTexImage2D":    {"CompressedTexImage2DOffset", "CompressedTexImage2D"},
		"compressedTexSubImage2D": {"CompressedTexSubImage2DOffset", "CompressedTexSubImage2D"},
		"texImage3D":              {"TexImage3DOffset", "", "TexImage3D", ""},
		"texSubImage3D":           {"TexSubImage3DOffset", "", "TexSubImage3D"},
		"compressedTexImage3D":    {"CompressedTexImage3DOffset", "CompressedTexImage3D"},
		"compressedTexSubImage3D": {"CompressedTexSubImage3DOffset", "CompressedTexSubImage3D"},
		"readPixels":              {"ReadPixels", "ReadPixelsOffset", ""},
	},
	ExtraJS: `    get_context: (sp, sn, v2) => {
      const c = rt.canvas(str(sp, sn));
      return put(c && c.getContext(v2 ? "webgl2" : "webgl"));
    },
`,
}
