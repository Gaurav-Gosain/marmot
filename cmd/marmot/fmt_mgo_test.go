package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestFormatMgoKeepsImports: marmot fmt on a .mgo file formats it and
// keeps every import, also C header imports that goimports cannot
// resolve (it dropped them as unused).
func TestFormatMgoKeepsImports(t *testing.T) {
	src := "package main\n\nimport (\n\t\"unsafe\"\n\t\"fmt\"\n\n\tm \"c:math.h?ldflags=-lm\"\n\tlibc \"c:stdlib.h\"\n\tstr \"c:string.h\"\n)\n\nenum   E {A,B}\n\nfunc main() {\n\tcs := libc.CString(\"x\")\n\tdefer libc.free(unsafe.Pointer(cs))\n\tfmt.Println(int(str.strlen(cs)), float64(m.sqrt(2)))\n}\n"
	want := "package main\n\nimport (\n\t\"fmt\"\n\t\"unsafe\"\n\n\tm \"c:math.h?ldflags=-lm\"\n\tlibc \"c:stdlib.h\"\n\tstr \"c:string.h\"\n)\n\nenum E { A, B }\n\nfunc main() {\n\tcs := libc.CString(\"x\")\n\tdefer libc.free(unsafe.Pointer(cs))\n\tfmt.Println(int(str.strlen(cs)), float64(m.sqrt(2)))\n}\n"
	got, err := formatMgo(filepath.Join(t.TempDir(), "main.mgo"), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	for _, imp := range []string{"c:math.h", "c:stdlib.h", "c:string.h"} {
		if !strings.Contains(string(got), imp) {
			t.Errorf("marmot fmt dropped the import %s", imp)
		}
	}
}
