package wasmfile

import (
	"bytes"
	"strings"
	"testing"
)

// A module with three exports and a name section: Clean keeps _start and
// memory, drops the name section, adds producers, and the result parses.
func TestClean(t *testing.T) {
	exp := encodeExports([]Export{{"memory", 2, 0}, {"_start", 0, 3}, {"asyncify_get_state", 0, 9}})
	name := appendName(nil, "name")
	name = append(name, 1, 2, 3)
	dbg := appendName(nil, ".debug_info")
	in := Encode([]Section{{1, []byte{0}}, {SecExport, exp}, {SecCustom, name}, {SecCustom, dbg}})
	out, err := Clean(in, Options{Keep: []string{"_start", "memory"}, StripNames: true, Producers: [][2]string{{"marmot", "dev"}}})
	if err != nil {
		t.Fatal(err)
	}
	ss, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) != 3 || ss[0].ID != 1 || ss[1].ID != SecExport || ss[2].Name() != "producers" {
		t.Fatalf("sections %+v", ss)
	}
	es, err := Exports(ss[1].Data)
	if err != nil || len(es) != 2 || es[0].Name != "memory" || es[1].Name != "_start" || es[1].Index != 3 {
		t.Fatalf("exports %+v %v", es, err)
	}
	if !bytes.Contains(ss[2].Data, []byte("processed-by")) || !bytes.Contains(ss[2].Data, []byte("marmot")) {
		t.Errorf("producers %q", ss[2].Data)
	}
	// Big LEB128 values survive.
	if v, _, _ := uleb(appendUleb(nil, 1<<40+5)); v != 1<<40+5 {
		t.Errorf("leb %d", v)
	}
}

// StripDWARF drops the .debug_ sections and keeps the name section
// (-target workers: names for tracebacks, no DWARF).
func TestCleanStripDWARF(t *testing.T) {
	name := append(appendName(nil, "name"), 1)
	in := Encode([]Section{{SecCustom, name}, {SecCustom, appendName(nil, ".debug_info")}, {SecCustom, appendName(nil, ".debug_line")}})
	out, err := Clean(in, Options{StripDWARF: true})
	if err != nil {
		t.Fatal(err)
	}
	ss, err := Parse(out)
	if err != nil || len(ss) != 1 || ss[0].Name() != "name" {
		t.Fatalf("sections %+v %v", ss, err)
	}
}

// StripDataNames drops subsection 9 of the name section and keeps the
// function (1) and global (7) names (-release).
func TestCleanStripDataNames(t *testing.T) {
	name := appendName(nil, "name")
	for _, id := range []byte{1, 7, 9} {
		name = append(name, id, 2, 'a', 'b')
	}
	in := Encode([]Section{{SecCustom, name}})
	out, err := Clean(in, Options{StripDataNames: true})
	if err != nil {
		t.Fatal(err)
	}
	ss, err := Parse(out)
	if err != nil || len(ss) != 1 || ss[0].Name() != "name" {
		t.Fatalf("sections %+v %v", ss, err)
	}
	ids, err := NameSubsections(ss[0].Data)
	if err != nil || !bytes.Equal(ids, []byte{1, 7}) {
		t.Fatalf("subsections %v %v, want [1 7]", ids, err)
	}
	if _, err := Clean(Encode([]Section{{SecCustom, append(appendName(nil, "name"), 9, 5)}}), Options{StripDataNames: true}); err == nil {
		t.Error("a cut short name section: want an error")
	}
}

// ImportModules lists each module once, past imports of every kind.
func TestImportModules(t *testing.T) {
	var imp []byte
	imp = append(imp, 5)
	add := func(mod, field string, desc ...byte) {
		imp = appendName(imp, mod)
		imp = appendName(imp, field)
		imp = append(imp, desc...)
	}
	add("wasi_snapshot_preview1", "fd_write", 0, 3)
	add("env", "memory", 2, 1, 1, 0x80, 0x01) // limits with a max
	add("webgl", "clear", 0, 1)
	add("env", "table", 1, 0x70, 0, 4)
	add("webgl", "flush", 0, 2)
	got, err := ImportModules(Encode([]Section{{1, []byte{0}}, {SecImport, imp}}))
	if err != nil {
		t.Fatal(err)
	}
	if want := "wasi_snapshot_preview1 env webgl"; strings.Join(got, " ") != want {
		t.Errorf("modules %q, want %s", got, want)
	}
	if _, err := ImportModules(Encode([]Section{{SecImport, imp[:len(imp)-3]}})); err == nil {
		t.Error("a cut section: no error")
	}
}

// TestCleanFeatures writes the features section once, replacing an old one,
// and a host reads it as lines.
func TestCleanFeatures(t *testing.T) {
	old := Section{SecCustom, append(appendName(nil, FeaturesSection), "old\n"...)}
	m, err := Clean(Encode([]Section{old}), Options{Features: []string{"netpoll"}})
	if err != nil {
		t.Fatal(err)
	}
	ss, err := Parse(m)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range ss {
		if s.Name() == FeaturesSection {
			got = append(got, string(s.Data[1+len(FeaturesSection):]))
		}
	}
	if len(got) != 1 || got[0] != "netpoll\n" {
		t.Errorf("features sections %q, want one with \"netpoll\\n\"", got)
	}
}
