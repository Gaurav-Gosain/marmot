package driver

import (
	"fmt"
	"strings"
)

// snapField is one field of the snapshot header: n 8-byte words of C type
// ctype. A pointer field X holds the label .Lsnap_X.
type snapField struct {
	name, ctype string
	n           int
	note        string
}

// snapHeader is the header of the snapshot table that assembleSnap emits
// and snap.c reads as snap_data. It is the single source of both:
// snapHeaderWords emits the words in this order, and snapHeaderC renders
// runtime/core/src/snap_header.h (go generate; TestSnapHeaderGenerated
// checks the file). The two sides were once written by hand, and a table
// placed inside the header crashed every snapshot binary whose init read
// GODEBUG (bug class: a table layout shared by Go and C).
var snapHeader = []snapField{
	{"magic", "uint64_t", 1, "SNAP_MAGIC"},
	{"nglobs", "uint64_t", 1, ""},
	{"globs", "const snap_gent *", 1, ""},
	{"nmaps", "uint64_t", 1, ""},
	{"maps", "void *const *", 1, ""},
	{"lo", "uintptr_t", 1, "the snapshot objects: first"},
	{"hi", "uintptr_t", 1, "the snapshot objects: end"},
	{"feat", "uint64_t", 6, "CPU features of the build machine"},
	{"hashkey", "uint64_t", 1, "runtime.hashkey of the runner"},
	{"ninputs", "uint64_t", 1, ""},
	{"inputs", "const struct snap_input *", 1, "the environment the inits read"},
	{"nargv0", "uint64_t", 1, ""},
	{"argv0", "uintptr_t *const *", 1, "string headers that hold os.Args[0] (patch slots)"},
}

//go:generate env MARMOT_UPDATE_SNAPHDR=1 go test -run TestSnapHeaderGenerated .

// snapHeaderC is the text of runtime/core/src/snap_header.h.
func snapHeaderC() string {
	var b strings.Builder
	b.WriteString("// Code generated from snapHeader in internal/driver/snapheader.go; DO NOT EDIT.\n")
	b.WriteString("// Regenerate: MARMOT_UPDATE_SNAPHDR=1 go test -run TestSnapHeaderGenerated ./internal/driver\n")
	b.WriteString("// snap.c includes it after snap_gent and struct snap_input.\n\n")
	for _, f := range snapHeader {
		if f.n > 1 {
			fmt.Fprintf(&b, "enum { SNAP_N%s = %d };\n", strings.ToUpper(f.name), f.n)
		}
	}
	b.WriteString("\n// The header of the snapshot table (driver snap.s, .Lsnap_tab).\ntypedef struct {\n")
	for _, f := range snapHeader {
		decl := f.ctype
		if !strings.HasSuffix(decl, "*") {
			decl += " "
		}
		decl += f.name
		if f.n > 1 {
			decl += "[SNAP_N" + strings.ToUpper(f.name) + "]"
		}
		if f.note != "" {
			fmt.Fprintf(&b, "  %s;  // %s\n", decl, f.note)
		} else {
			fmt.Fprintf(&b, "  %s;\n", decl)
		}
	}
	b.WriteString("} snap_data;\n")
	return b.String()
}

// snapHeaderWords returns the header words, in snapHeader order, from the
// values of each field (vals[name]: n words). A field without its n words
// is a bug in the caller.
func snapHeaderWords(vals map[string][]string) []string {
	var out []string
	for _, f := range snapHeader {
		v := vals[f.name]
		if len(v) != f.n {
			panic(fmt.Sprintf("snapshot header field %s: %d words, want %d", f.name, len(v), f.n))
		}
		out = append(out, v...)
	}
	if len(vals) != len(snapHeader) {
		panic("snapshot header: a value for a field that snapHeader does not have")
	}
	return out
}
